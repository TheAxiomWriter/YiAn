"""Offline proxy integration checks. Synthetic passwords and a temporary test CA only."""
import argparse, base64, contextlib, hashlib, http.server, json, os, secrets, select
import socket, ssl, subprocess, tempfile, threading
from pathlib import Path
from urllib.parse import quote, urlsplit

def start(handler,tls=None,interface="127.0.0.1"):
    server=http.server.ThreadingHTTPServer((interface,0),handler)
    if tls:server.socket=tls.wrap_socket(server.socket,server_side=True)
    threading.Thread(target=server.serve_forever,daemon=True).start()
    return server

def check_suite(binary,td):
    checks={}
    def check(label, passed):
        checks[label]=bool(passed)
        if not passed:print("FAIL",label)
    username="tester-"+secrets.token_hex(8)
    password=secrets.token_hex(12)+"@:#/% +"
    encoded_user=quote(username,safe="")
    encoded_pw=quote(password,safe="")
    token=base64.b64encode((username+":"+password).encode()).decode()
    invalid="wrong-"+secrets.token_hex(12)
    private=[username,password,encoded_pw,token,invalid]
    cert,key=td/"ca.crt",td/"ca.key"
    # The test CA and all sockets exist only while running this test.
    subprocess.run(["openssl","req","-x509","-newkey","rsa:2048","-nodes","-keyout",str(key),
                    "-out",str(cert),"-days","1","-subj","/CN=reader.test","-addext",
                    "subjectAltName=DNS:reader.test,DNS:content.test,DNS:localhost,IP:127.0.0.1,IP:127.0.0.2"],
                    env={"PATH":os.environ.get("PATH",os.defpath)},stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
    tls=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert,key)
    events=[]
    class Base(http.server.BaseHTTPRequestHandler):
        def log_message(self,*a):pass
        def handle(self):
            with contextlib.suppress(OSError):super().handle()
        def reply(self,body,status=200,extra=None,reason=None,kind="text/html; charset=utf-8"):
            data=body.encode()
            self.send_response(status,reason)
            self.send_header("Content-Type",kind)
            self.send_header("Content-Length",str(len(data)))
            for k,v in (extra or {}).items():self.send_header(k,v)
            self.end_headers()
            self.wfile.write(data)
    class Origin(Base):
        def do_GET(self):
            events.append(("origin",bool(self.headers.get("Proxy-Authorization") or self.headers.get("Authorization"))))
            if self.path=="/redirect":return self.reply("",302,{"Location":"https://content.test/done"})
            if self.path=="/form":return self.reply('<form action="/done"><input name="q" value="demo"></form>')
            if self.path=="/js":return self.reply('<main>loading</main><script src="/app.js"></script>')
            if self.path=="/app.js":return self.reply("fetch('/msg').then(r=>r.text()).then(s=>document.querySelector('main').textContent=s)",kind="application/javascript")
            if self.path=="/msg":return self.reply("script-through-proxy",kind="text/plain")
            return self.reply("<main>tunnel-ok</main>",extra={"Set-Cookie":"localtest=ok; Secure; HttpOnly; Path=/"})
    origin=start(Origin,tls)
    class Proxy(Base):
        def authorized(self):
            auth=self.headers.get("Proxy-Authorization")
            events.append((self.command,auth=="Basic "+token))
            if auth!="Basic "+token:
                # Deliberately include a fake secret in the 407 reason and body.
                self.reply(invalid+" "+username,407,{"Proxy-Authenticate":'Basic realm="fixture"',"Set-Cookie":"x="+invalid},reason=invalid)
                return False
            return True
        def do_GET(self):
            if not self.authorized():return
            if urlsplit(self.path).hostname!="reader.test":return self.reply("",403)
            self.reply("<main>forward-ok</main>")
        def do_CONNECT(self):
            if not self.authorized():return
            if self.path=="denied.test:443":return self.reply("",403,reason=invalid)
            if self.path not in ("reader.test:443","content.test:443"):return self.reply("",403)
            # Strict local mapping. No external resolution or outgoing traffic.
            with socket.create_connection(origin.server_address,timeout=3) as remote:
                self.send_response_only(200)
                self.end_headers()
                self.wfile.flush()
                while True:
                    r,_,_=select.select([remote,self.connection],[],[],4)
                    if not r:return
                    for sock in r:
                        data=sock.recv(65536)
                        if not data:return
                        (self.connection if sock is remote else remote).sendall(data)
    proxy=start(Proxy,interface="127.0.0.2")
    secure=start(Proxy,tls)
    port=proxy.server_port
    base="http://"+encoded_user+":"+encoded_pw+"@127.0.0.2:"+str(port)
    sslproxy="https://"+encoded_user+":"+encoded_pw+"@localhost:"+str(secure.server_port)
    bad=base.replace(encoded_pw,invalid)
    normal="https://reader.test/"
    basic_env={"HTTPS_PROXY":base,"HTTP_PROXY":base}
    checked=0
    def run(args,env,code=0,trust=True,as_json=True):
        nonlocal checked
        proc_env={"PATH":os.defpath,"YIAN_STATE_DIR":str(td/"state"),**env}
        if trust:proc_env["SSL_CERT_FILE"]=str(cert)
        cmd=[binary,"--format","json",*args] if as_json else [binary,*args]
        p=subprocess.run(cmd,env=proc_env,stdin=subprocess.DEVNULL,capture_output=True,timeout=10)
        if any(value.encode() in p.stdout+p.stderr for value in private):
            raise AssertionError("proxy secret in process output")
        checked+=1
        if p.returncode!=code:raise AssertionError("wrong exit status in trial "+str(checked)+" got "+str(p.returncode))
        if as_json:return json.loads(p.stdout)
        return p.stderr
    try:
        config=run(["--config"],basic_env)
        check("safe_config",config["proxy"]["https"]=="basic" and config["proxy"]["http"]=="basic" and "127.0.0.2" not in str(config))
        d=run(["--session","isolate",normal],{"HTTPS_PROXY":base})
        check("uppercase_HTTPS_PROXY",d["text"]=="tunnel-ok" and d["proxied_requests"]==1)
        d=run(["--require-proxy",normal],{"https_proxy":base+"/","HTTPS_PROXY":bad})
        check("lowercase_priority",d["ok"] and d["proxied_requests"]==1)
        d=run([normal],{"HTTPS_PROXY":sslproxy})
        check("TLS_to_authenticated_proxy",d["ok"] and d["proxied_requests"]==1)
        d=run(["http://reader.test/"],{"HTTP_PROXY":base})
        check("HTTP_forward",d["text"]=="forward-ok" and d["proxied_requests"]==1)
        d=run(["http://reader.test/"],{"http_proxy":base,"HTTP_PROXY":bad})
        check("lowercase_http_proxy",d["ok"] and d["proxied_requests"]==1)
        d=run(["--require-proxy",normal+"redirect"],basic_env)
        check("redirect_rechecks_proxy",d["ok"] and d["proxied_requests"]==2 and d["final_url"]=="https://content.test/done")
        d=run(["--require-proxy","--mode","js","--expect","script-through-proxy",normal+"js"],basic_env)
        check("script_and_fetch",d["ok"] and d["proxied_requests"]==3 and d["scripts"]==1)
        d=run(["--profile","dot","--require-proxy",normal,normal,normal],basic_env)
        check("concurrent_workers",len(d)==3 and all(x["ok"] and x["proxied_requests"]==1 for x in d))
        check("origin_never_received_auth",any(x=="origin" for x,_ in events) and not any(x=="origin" and v for x,v in events))
        check("encoded_special_chars",all(v for x,v in events if x!="origin"))
        forced=dict(basic_env,YIAN_REQUIRE_PROXY="1")
        config=run(["--config","--require-proxy=false"],forced)
        check("host_config",config["proxy"]["required"] and "127.0.0.2" not in str(config))
        check("host_unset_default",not run(["--config"],{})["proxy"]["required"])
        for value in ("","0"):
            env={"YIAN_REQUIRE_PROXY":value}
            check("host_preserves_cli_"+(value or "empty"),not run(["--config"],env)["proxy"]["required"]
                  and run(["--config","--require-proxy"],env)["proxy"]["required"])
        msg=run(["--config"],{"YIAN_REQUIRE_PROXY":invalid},2,as_json=False)
        check("host_invalid_sanitized",b"YIAN_REQUIRE_PROXY" in msg)
        msg=run(["--local","--config"],forced,2,as_json=False)
        check("host_local_conflict",b"--local" in msg)
        before=len(events)
        proc=subprocess.run([binary,"--internal-page"],env={"YIAN_REQUIRE_PROXY":"1"},
                            input=b'{"MiB":96,"Local":true}',capture_output=True,timeout=5)
        check("host_internal_local_conflict",proc.returncode==125 and not proc.stdout)
        d=run(["--require-proxy=false",normal],{"YIAN_REQUIRE_PROXY":"1"},1)
        check("host_missing_proxy",d["error"]=="proxy_required" and len(events)==before)
        d=run([normal],dict(forced,NO_PROXY=".test"),1)
        check("host_no_proxy",d["error"]=="proxy_required" and len(events)==before)
        d=run([normal+"redirect"],dict(forced,NO_PROXY="content.test"),1)
        check("host_redirect_rechecked",d["error"]=="proxy_required" and d["proxied_requests"]==1)
        d=run(["--mode","js",normal+"js"],forced)
        check("host_script_fetch",d["ok"] and d["proxied_requests"]==3 and d["text"]=="script-through-proxy")
        d=run(["--submit","form",normal+"form"],forced)
        check("host_form",d["ok"] and d["proxied_requests"]==2 and d["text"]=="tunnel-ok")
        d=run([normal],dict(forced,HTTPS_PROXY=bad),1)
        check("host_407",d["error"]=="proxy_auth" and not d.get("text"))
        d=run([normal],{"HTTPS_PROXY":bad},1)
        check("407_connect",d["error"]=="proxy_auth" and not d.get("text"))
        d=run(["--session","badcase","http://reader.test/"],{"HTTP_PROXY":bad},1)
        check("407_http",d["error"]=="proxy_auth" and not d.get("text"))
        check("407_plain_output",b"proxy_auth" in run([normal],{"HTTPS_PROXY":bad},1,as_json=False))
        d=run(["https://denied.test/"],basic_env,1)
        check("proxy_refusal_stops",d["error"]=="proxy_connect" and "403" in d["detail"])
        d=run([normal],basic_env,1,trust=False)
        check("origin_cert_required",d["error"]=="proxy_tls")
        d=run([normal],{"HTTPS_PROXY":sslproxy},1,trust=False)
        check("proxy_cert_required",d["error"]=="proxy_tls")
        before=len(events)
        d=run(["--require-proxy",normal],dict(basic_env,NO_PROXY=".test"),1)
        check("NO_PROXY_required",d["error"]=="proxy_required" and len(events)==before)
        d=run(["--require-proxy",normal],dict(basic_env,no_proxy="reader.test:443"),1)
        check("no_proxy_required",d["error"]=="proxy_required" and len(events)==before)
        d=run(["--require-proxy",normal],{},1)
        check("required_unset",d["error"]=="proxy_required")
        d=run([normal],{"HTTPS_PROXY":base+"?bad="+invalid},1)
        check("invalid_proxy_closed",d["error"]=="proxy_config")
        d=run(["http://reader.test/"],dict(basic_env,REQUEST_METHOD="GET"),1)
        check("CGI_protection",d["error"]=="proxy_config")
        d=run(["https://169.254.169.254/"],basic_env,1)
        check("reserved_address_blocked",d["error"]=="proxy_target" and len(events)==before)
        d=run(["https://10.20.30.40/"],dict(basic_env,NO_PROXY="10.0.0.0/8"),1)
        check("NO_PROXY_direct_still_guarded",d["error"]=="load" and len(events)==before)
        d=run(["--local","https://127.0.0.1:"+str(origin.server_port)+"/"],basic_env)
        check("local_isolated",d["ok"] and d.get("proxied_requests",0)==0 and len(events)==before+1)
        with socket.socket() as disabled:
            disabled.bind(("127.0.0.1",0))
            d=run([normal],{"HTTPS_PROXY":"http://127.0.0.1:"+str(disabled.getsockname()[1])},1)
            check("unavailable_proxy_no_retry_direct",d["error"]=="proxy_connect")
            d=run(["--proxy","http://127.0.0.1:"+str(disabled.getsockname()[1]),normal],forced,1)
            check("host_explicit_no_fallback",d["error"]=="proxy_connect")
        check("session_files_sanitized",not any(x.encode() in f.read_bytes() for f in (td/"state").glob("*") for x in private))
        check("config_stdout_stderr_sanitized",checked>0)
    finally:
        for srv in (origin,proxy,secure):
            srv.shutdown()
            srv.server_close()
    return {"sha256":hashlib.sha256(Path(binary).read_bytes()).hexdigest(),"trials":checked,"checks":checks}

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--bin",default="./yian")
    parser.add_argument("--out",default="proxy-check.json")
    args=parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="yian-proxy-") as temp:
        report=check_suite(str(Path(args.bin).resolve()),Path(temp))
    Path(args.out).write_text(json.dumps(report,indent=2)+"\n")
    print("proxy",sum(report["checks"].values()),"/",len(report["checks"]),"checks")
    raise SystemExit(0 if all(report["checks"].values()) else 1)

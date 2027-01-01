"""Offline end-to-end Linux acceptance and performance suite. Python 3.11+, stdlib."""
import argparse, contextlib, gzip, hashlib, http.server, json, os, pathlib, platform
import pty, select, shutil, signal, ssl, statistics, subprocess, tempfile, threading, time
from urllib.parse import parse_qs, urlsplit

Path=pathlib.Path
STATIC = """<!doctype html><title>测试书架</title><nav>菜单噪声</nav>
<main><h1>清晨</h1><p>窗边的书房，读到第七页。<a href="/detail">详情</a></p>
<aside>广告噪声</aside><p hidden>隐藏内容</p></main>"""
LOGIN = """<title>Test login</title><main><h1>请登录</h1><form id="entry" method="post" action="/auth">
<input type=hidden name=csrf value=paper-token>
<label>用户名<input name=user></label><label>密码<input type=password name=password></label>
<input type=checkbox checked name=agree><input type=checkbox name=skip>
<select name=lang><option>en</option><option selected value=zh>中文</option></select>
<button>提交</button></form></main>"""
PAGES = {
 "/article":STATIC, "/login":LOGIN,
 "/inline": """<title>脚本</title><main id=story>未就绪</main><script>
 let h = document.createElement('h1'); h.textContent = '内联就绪';
 const s = document.querySelector('#story'); s.replaceChildren(h);
 s.dataset.key='ok'; if(s.dataset.key!=='ok') h.remove();</script>""",
 "/timer":"""<main id=delay>稍候</main><script>
 document.addEventListener('DOMContentLoaded', () => setTimeout(() => {
 document.getElementById('delay').innerHTML = '<p>延时就绪</p>'},35));</script>""",
 "/external":"""<main>载入中</main><script src="/client.js"></script>""",
 "/xhr":"""<main id=x>载入</main><script>
 const xhr=new XMLHttpRequest();xhr.open('GET','/data');
 xhr.onload=()=>{document.getElementById('x').textContent=JSON.parse(xhr.responseText).text};xhr.send();
 </script>""",
 "/action":"""<main><button id=go>打开</button><p id=target></p></main><script>
 document.querySelector('#go').addEventListener('click',()=>document.querySelector('#target').innerText='按钮成功')
 </script>""",
 "/badjs":"<main>加载失败</main><script>throw Error('expected failure')</script>",
 "/loop":"<main>转圈</main><script>while(true){}</script>",
 "/grow":"<main>资源上限</main><script>let a=[];while(true){a.push(new Uint8Array(1048576).fill(1))}</script>",
 "/big":"<main>"+"<p>明亮的光从书页间落下。</p>"*9500+"</main>",
 "/otp":"""<title>人工确认</title><main>请使用演示码 123789<form method=post action=/check>
 <input autocomplete=one-time-code name=otp></form></main>""",
 "/blocked":"""<title>Just a moment</title><form action=/unexpected method=post><input name=test></form>
 <script>fetch('/unexpected')</script>""",
 "/origin":"""<main>同源检查</main><script>fetch('https://example.org/data').catch(()=>{})</script>""",
 "/csp":"""<main>安全策略</main><script>fetch('/unexpected')</script>""",
 "/badform":"""<form action="https://example.com/" method=post><input name=example></form>""",
 "/nested":"<main>"+"<div>"*190+"禁止深层结构"+"</div>"*190+"</main>",
 "/docwrite":"<main><script>document.write('<strong>动态写入</strong>')</script></main>",
}
HITS={}
class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def handle(self):
        # Limit and crash tests deliberately close sockets before reading the body.
        with contextlib.suppress(ConnectionResetError,BrokenPipeError):
            super().handle()
    def log_message(self,*a):pass
    def reply(self,body="",status=200,kind="text/html; charset=utf-8",headers=None):
        if isinstance(body,str):body=body.encode()
        try:
            self.send_response(status)
            self.send_header("Content-Type",kind)
            for k,v in (headers or {}).items():self.send_header(k,v)
            self.send_header("Content-Length",str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except (BrokenPipeError,ConnectionResetError):pass
    def do_GET(self):
        path=urlsplit(self.path).path
        HITS[path]=HITS.get(path,0)+1
        if path=="/login":return self.reply(LOGIN,headers={"Set-Cookie":"nonce=test-nonce; Path=/; HttpOnly"})
        if path=="/private":
            if "logged=in" in self.headers.get("Cookie",""):return self.reply("<main>登录成功，独立书架</main>")
            return self.reply("请登录",401)
        if path=="/logout":return self.reply("退出成功",headers={"Set-Cookie":"logged=; Max-Age=0; Path=/"})
        if path=="/redirect":return self.reply("",302,headers={"Location":"/article"})
        if path=="/redirect-loop":return self.reply("",302,headers={"Location":"/redirect-loop"})
        if path=="/gzip":return self.reply(gzip.compress(STATIC.encode()),headers={"Content-Encoding":"gzip"})
        if path=="/gbk":return self.reply("<main>中文转码</main>".encode("gbk"),kind="text/html; charset=gbk")
        if path=="/client.js":return self.reply("""window.addEventListener('load',async()=>{
            const d=await (await fetch('/data')).json(); document.querySelector('main').textContent=d.text; });""",kind="application/javascript")
        if path=="/data":return self.reply('{"text":"接口就绪"}',kind="application/json")
        if path=="/csp":return self.reply(PAGES[path],headers={"Content-Security-Policy":"script-src 'none'"})
        if path=="/denied":return self.reply("不可访问",403)
        if path=="/limited":return self.reply("请稍后再试",429)
        if path=="/slow":time.sleep(1.5);return self.reply(STATIC)
        if path=="/parallel":
            time.sleep(.06)
            return self.reply("<main id=read>"+"<p>清风穿过松林，书房的窗一直开着。</p>"*1800+
                "</main><script>document.querySelector('main').insertAdjacentHTML('beforeend','<p>脚本已完成</p>')</script>")
        self.reply(PAGES.get(path,"missing"),200 if path in PAGES else 404)
    def do_POST(self):
        path=urlsplit(self.path).path
        HITS[path]=HITS.get(path,0)+1
        form=parse_qs(self.rfile.read(int(self.headers.get("Content-Length",0))).decode())
        if path=="/auth" and "nonce=test-nonce" in self.headers.get("Cookie","") and form=={
                "csrf":["paper-token"],"user":["test-user"],"password":["local-only"],"lang":["zh"],"agree":["on"]}:
            return self.reply("",303,headers={"Location":"/private","Set-Cookie":"logged=in; Path=/; HttpOnly; Max-Age=1800"})
        if path=="/check" and form=={"otp":["123789"]}:return self.reply("<main>人工验证完成</main>")
        self.reply("登录失败",403)

def proc_info(pid):
    try:
        info=Path("/proc",str(pid),"status").read_text().splitlines()
        return {v.split(":")[0]:int(v.split()[1]) for v in info if v.startswith(("VmRSS:","VmHWM:"))}
    except (ValueError,IndexError,OSError):return {}

def children(pid):
    result=set()
    for task in Path("/proc",str(pid),"task").glob("*"):
        try:result.update(map(int,(task/"children").read_text().split()))
        except OSError:pass
    return result

def measure(cmd,env,stdin=None,kill=False):
    # Capture worker getrusage peaks from YiAn and sample the entire process tree.
    with tempfile.TemporaryFile() as out, tempfile.TemporaryFile() as err:
        start=time.perf_counter()
        p=subprocess.Popen(cmd,stdin=subprocess.PIPE if stdin else subprocess.DEVNULL,stdout=out,stderr=err,env=env)
        if stdin:
            p.stdin.write(stdin);p.stdin.close()
        parent=tree=live=0
        killed=False
        while p.poll() is None:
            info=proc_info(p.pid)
            parent=max(parent,info.get("VmHWM",0))
            kids=children(p.pid)
            live=max(live,len(kids))
            tree=max(tree,info.get("VmRSS",0)+sum(proc_info(c).get("VmRSS",0) for c in kids))
            if kill and not killed and kids and time.perf_counter()-start>.08:
                try:os.kill(next(iter(kids)),signal.SIGKILL);killed=True
                except ProcessLookupError:pass
            if time.perf_counter()-start>20:
                p.kill();p.wait();raise TimeoutError("parent hung")
            time.sleep(.001)
        elapsed=round(1000*(time.perf_counter()-start),3)
        out.seek(0);err.seek(0)
        raw=out.read()
        if p.returncode not in (0,1):raise RuntimeError((cmd,err.read()[:500],raw[:200]))
        data=json.loads(raw)
        ds=data if isinstance(data,list) else [data]
        peak=max(row.get("worker_peak_kib",0) for row in ds)
        return ds,dict(code=p.returncode,elapsed_ms=elapsed,output_chars=len(raw.decode("utf-8")),parent_sample_kib=parent,worker_peak_kib=peak,
                       tree_sample_kib=tree,max_live=live,killed=killed)

def handover(cmd,env):
    pid,fd=pty.fork()
    if pid==0:
        os.execve(cmd[0],cmd,env)
    output=b""
    try:
        for key in [b"0",b"123789",b"yes"]:
            buf=b""
            while b"> " not in buf:
                if not select.select([fd],[],[],4)[0]:raise TimeoutError("manual input timeout")
                buf+=os.read(fd,4096)
            output+=buf
            os.write(fd,key+b"\n")
        while select.select([fd],[],[],4)[0]:
            try:
                b=os.read(fd,4096)
                if not b:break
                output+=b
            except OSError:break
        _,status=os.waitpid(pid,0)
        return status==0 and "人工验证完成".encode() in output and b'"ok":true' in output
    finally:
        os.close(fd)
        with contextlib.suppress(ChildProcessError):
            if os.waitpid(pid,os.WNOHANG)==(0,0):
                os.kill(pid,signal.SIGKILL);os.waitpid(pid,0)

def server(tls=None):
    s=http.server.ThreadingHTTPServer(("127.0.0.1",0),Handler)
    if tls:s.socket=tls.wrap_socket(s.socket,server_side=True)
    threading.Thread(target=s.serve_forever,daemon=True).start()
    return s,("https" if tls else "http")+"://127.0.0.1:"+str(s.server_port)

def suite(binary,tmp,profile,repeats):
    env={"PATH":os.defpath,"YIAN_STATE_DIR":str(tmp/"state"),"PYTHONDONTWRITEBYTECODE":"1"}
    http,base=server()
    cli=[binary,"--profile",profile,"--format","json","--local"]
    def test(mode,paths,opts=(),stdin=None,kill=False):
        return measure(cli+["--mode",mode]+list(opts)+[base+x for x in paths],env,stdin,kill)
    result={"profile":profile,"sha256":hashlib.sha256(Path(binary).read_bytes()).hexdigest(),
       "kernel":platform.release(),"os":platform.freedesktop_os_release()["PRETTY_NAME"],
       "cpu":next(line.split(":")[-1].strip() for line in Path("/proc/cpuinfo").read_text().splitlines() if line.startswith("model name")),
       "cpu_allowed":len(os.sched_getaffinity(0)),
       "mem_kib":{r.split(":")[0]:int(r.split()[1]) for r in Path("/proc/meminfo").read_text().splitlines() if r.startswith(("MemTotal:","MemAvailable:","SwapTotal:"))},
       "checks":{},"cases":[],"resource":[],"startup":[]}
    def check(k,cond,extra=None):
        result["checks"][k]=bool(cond)
        if not cond:print("FAIL",k,str(extra)[:500],flush=True)
    # A new process per trial. --version is launch overhead only.
    for _ in range(repeats):
        t=time.perf_counter()
        subprocess.check_output([binary,"--version"],env=env)
        result["startup"].append(round(1000*(time.perf_counter()-t),3))
    for mode in ("static","js"):
        for path,token,kind in [("/article","第七页","static"),("/redirect","第七页","static"),
            ("/gzip","第七页","static"),("/gbk","中文转码","static"),
            ("/inline","内联就绪","js"),("/external","接口就绪","js"),("/timer","延时就绪","js"),
            ("/xhr","接口就绪","js"),("/docwrite","动态写入","js"),("/login","登录成功","login")]:
            opts=["--expect",token,"--links"]
            stdin=None
            if kind=="login":
                opts+=["--session","login-"+mode,"--submit","form#entry","--fields","-"]
                stdin=b'{"user":"test-user","password":"local-only"}'
            ds,m=test(mode,[path],opts,stdin)
            d=ds[0]
            success=d["ok"] and token in d.get("text","") and "噪声" not in d["text"] and "隐藏内容" not in d["text"]
            if kind=="static" and path!="/gbk":success=success and len(d.get("links",[]))==1
            check(mode+path,success==(mode=="js" or kind!="js"),d)
            if mode=="static" and kind=="js":check("no-js"+path,d.get("error")=="expect" and d["requests"]==1,d)
            result["cases"].append(dict(mode=mode,path=path,kind=kind,success=success,error=d.get("error"),page_ms=d["page_ms"],requests=d["requests"],**m))
        for trial in range(repeats):
            for path in ["/article","/big"]:
                ds,m=test(mode,[path])
                check(mode+path+"-"+str(trial),ds[0]["ok"] and (path!="/big" or len(ds[0]["text"])>100000),ds[0].get("error"))
                result["resource"].append(dict(mode=mode,case=path,page_ms=ds[0]["page_ms"],**m))
        for jobs in (1,2,4) if mode=="static" else (1,2):
            ds,m=test(mode,["/parallel"]*8,["-j",str(jobs)])
            check(mode+"-parallel-"+str(jobs),all(d["ok"] and (("脚本已完成" in d["text"])==(mode=="js")) for d in ds) and len(ds)==8 and m["max_live"]<=jobs,m)
            result["resource"].append(dict(mode=mode,case="parallel",jobs=jobs,count=len(ds),**m))
        ds,m=test(mode,["/article"]*50)
        check(mode+"-50-pages",len(ds)==50 and all(d["ok"] for d in ds),m)
        result["resource"].append(dict(mode=mode,case="batch",count=len(ds),
            first10_peak_kib=max(d["worker_peak_kib"] for d in ds[:10]),
            last10_peak_kib=max(d["worker_peak_kib"] for d in ds[-10:]),**m))
        ds,m=test(mode,["/slow","/article"],["-j","1"],kill=True)
        check(mode+"-kill-recovery",m["killed"] and ds[0].get("error")=="worker_crash" and ds[1]["ok"] and m["code"]==1,ds)
        result["resource"].append(dict(mode=mode,case="kill",errors=[r.get("error") for r in ds],**m))
        ds,m=test(mode,["/private"],["--session","login-"+mode])
        check(mode+"-persistence",ds[0]["ok"] and "独立书架" in ds[0]["text"],ds)
        ds,m=test(mode,["/private"],["--session","other"])
        check(mode+"-isolation",ds[0].get("error")=="access_denied",ds)
        ds,m=test(mode,["/logout","/private"],["--session","login-"+mode])
        check(mode+"-expiry",ds[0]["ok"] and ds[1].get("error")=="access_denied",ds)
    for path,opts,want in [
        ("/loop",["--js-time","100ms"],"javascript"),("/slow",["--timeout","200ms"],"timeout"),
        ("/redirect-loop",[],"load"),("/nested",[],"load"),("/big",["--bytes","4096"],"load"),
        ("/denied",[],"access_denied"),("/limited",[],"rate_limited"),("/csp",[],"javascript"),
        ("/badjs",[],"javascript"),("/otp",[],"manual_required"),("/blocked",[],"manual_required")]:
        ds,m=test("js",[path,"/article"],["-j","1"]+opts)
        if want == "rate_limited":
            # The current batch must stop this host, but the next task must recover.
            check("stop"+path,ds[0].get("status")==429 and ds[0].get("error")==want and
                  ds[1].get("error")=="skipped" and ds[1].get("detail")=="rate_limited"
                  and ds[1].get("requests")==0 and m["code"]==1,ds)
            fresh,restored=test("js",["/article"],["-j","1"])
            check("recover"+path,fresh[0]["ok"] and restored["code"]==0,fresh)
            continue
        check("recover"+path,ds[0].get("error")==want and ds[1]["ok"] and m["code"]==1,ds)
    ds,m=test("js",["/grow","/article"],["--mem","40","-j","1","--js-time","1s"])
    check("memory-recovery",ds[0].get("error") in {"worker_crash","memory_limit"} and ds[1]["ok"],ds)
    result["resource"].append(dict(mode="js",case="memory",errors=[x.get("error") for x in ds],**m))
    ds,m=test("js",["/origin"])
    check("fetch-origin",ds[0]["requests"]==1 and "fetch_origin_blocked" in ds[0].get("warnings",[]),ds)
    ds,m=test("js",["/action"],["--click","#go","--select","#target","--expect","按钮成功"])
    check("click",ds[0]["ok"],ds)
    ds,m=test("static",["/badform"],["--submit","form"])
    check("form-origin",ds[0].get("error")=="form" and ds[0]["requests"]==1,ds)
    ds,m=test("js",["/blocked"],["--submit","form"])
    check("verification-stop",ds[0].get("error")=="manual_required" and not HITS.get("/unexpected"),ds)
    check("manual-tty",handover(cli+["--interactive",base+"/otp"],env))
    check("session-file",all((x.stat().st_mode&0o777)==0o600 for x in (tmp/"state").iterdir()))
    ds,m=measure([binary,"--format","json",base+"/article"],env)
    check("default-network",ds[0].get("error")=="load",ds)
    for fmt,tok in [("md","# 清晨"),("text","清晨")]:
        c=subprocess.run([binary,"--local","--format",fmt,base+"/article"],env=env,capture_output=True)
        check(fmt,c.returncode==0 and tok in c.stdout.decode() and ("[详情]" in c.stdout.decode())==(fmt=="md"))
    raw=subprocess.check_output([binary,"--local","--format","jsonl","--batch","-"],env=env,input=(base+"/article\n"+base+"/gbk\n").encode())
    check("jsonl-stdin",len(raw.splitlines())==2 and "中文转码" in json.loads(raw.splitlines()[1])["text"])
    if shutil.which("openssl"):
        crt,key=tmp/"test.crt",tmp/"test.key"
        subprocess.run(["openssl","req","-x509","-newkey","rsa:2048","-nodes","-keyout",str(key),"-out",str(crt),"-days","1",
                        "-subj","/CN=localhost","-addext","subjectAltName=IP:127.0.0.1"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
        tls=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(crt,key)
        https,host=server(tls)
        ds,m=measure(cli+[host+"/article"],env)
        check("tls-untrusted",ds[0].get("error")=="load" and "certificate" in ds[0].get("detail",""),ds)
        ds,m=measure(cli+[host+"/article"],dict(env,SSL_CERT_FILE=str(crt)))
        check("tls-trusted",ds[0]["ok"] and "第七页" in ds[0]["text"],ds)
        https.shutdown();https.server_close()
    http.shutdown();http.server_close()
    return result

if __name__=="__main__":
    a=argparse.ArgumentParser()
    a.add_argument("--bin",default="./yian")
    a.add_argument("--profile",default="muse",choices=["muse","dot","gemini"])
    a.add_argument("--out",default="bench.json")
    a.add_argument("--repeat",type=int,default=5)
    args=a.parse_args()
    if args.profile=="gemini":
        os.sched_setaffinity(0,sorted(os.sched_getaffinity(0))[:2])
    with tempfile.TemporaryDirectory(prefix="yian-") as tmp:
        res=suite(str(Path(args.bin).resolve()),Path(tmp),args.profile,max(1,args.repeat))
    Path(args.out).write_text(json.dumps(res,ensure_ascii=False,indent=2)+"\n")
    print(args.profile,sum(res["checks"].values()),"/",len(res["checks"]),"checks")
    for mode in ("static","js"):
        rows=[r for r in res["cases"] if r["mode"]==mode]
        print(mode,"content",sum(r["success"] for r in rows),"/",len(rows))
        print("median launch+article ms",statistics.median(r["elapsed_ms"] for r in res["resource"] if r["case"]=="/article" and r["mode"]==mode))
    raise SystemExit(0 if all(res["checks"].values()) else 1)

"""Run a small, read-only HTTPS sample. Never use a real account."""
import argparse, json, os, subprocess, time
from pathlib import Path

# Host, content and method are identical between modes. Content assertions matter.
CASES = [
    ("static", "https://example.com/", "documentation examples"),
    ("static", "https://books.toscrape.com/", "A Light in the Attic"),
    ("static", "https://quotes.toscrape.com/", "Einstein"),
    ("js", "https://quotes.toscrape.com/js/", "Einstein"),
    ("js", "https://quotes.toscrape.com/js-delayed/?delay=80", "Einstein"),
    ("login_get", "https://quotes.toscrape.com/login", "Username"),
    ("js", "https://www.scrapingcourse.com/javascript-rendering", '[data-testid="product-name"]'),
]

def run(binary, proxy="", profile="muse"):
    rows = []
    for mode in ("static", "js"):
        for kind,url,token in CASES:
            match="--select" if token.startswith("[") else "--expect"
            cmd = [binary, "--mode", mode, "--profile", profile, "--format", "json",
                   match,token,"--timeout","20s","--js-time","10s","--wait","1s"]
            if proxy:
                cmd.extend(["--proxy",proxy])
            before = time.monotonic()
            proc = subprocess.run(cmd+[url],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=23)
            d=json.loads(proc.stdout)
            if match=="--select":
                d["ok"] = d["ok"] and bool(d.get("text","").strip())
            if url=="https://example.com/":
                d["ok"] = d["ok"] and d.get("title")=="Example Domain"
            if kind=="login_get":
                d["ok"] = d["ok"] and any(any("password" in x for x in (f.get("fields") or [])) for f in d.get("forms",[]))
            row = {k:v for k,v in d.items() if k not in ["text","links","forms","title"]}
            row.update(kind=kind,assertion=token,elapsed_ms=round(1000*(time.monotonic()-before),2))
            rows.append(row)
            print(json.dumps(row, ensure_ascii=False),flush=True)
            time.sleep(.45)
    return {"profile":profile, "local_proxy":bool(proxy),"rows":rows}

if __name__=="__main__":
    a = argparse.ArgumentParser()
    a.add_argument("--bin",default="./yian")
    a.add_argument("--profile",default="muse")
    a.add_argument("--out",default="public.json")
    a.add_argument("--proxy",default="")
    args=a.parse_args()
    Path(args.out).write_text(json.dumps(run(args.bin,args.proxy,args.profile),indent=2,ensure_ascii=False)+"\n")

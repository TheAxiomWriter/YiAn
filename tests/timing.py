"""Linux process-cold trials. Only the temporary copy gets the eviction hint."""
import argparse, hashlib, json, os, shutil, statistics, tempfile
from pathlib import Path
from bench import server, measure

def run(binary,folder,repeats):
    b=shutil.copyfile(binary,str(Path(folder)/"yian"))
    os.chmod(b,0o700)
    old=os.sched_getaffinity(0)
    rows=[]
    s,base=server()
    try:
        for role in ["muse","dot","gemini"]:
            os.sched_setaffinity(0,sorted(old)[:2] if role=="gemini" else old)
            for mode,path,token in [("static","/article","第七页"),("js","/inline","内联就绪")]:
                for hint in [False,True]:
                    series=[]
                    for i in range(repeats):
                        if hint:
                            with open(b,"rb") as f:
                                os.fsync(f.fileno())
                                os.posix_fadvise(f.fileno(),0,0,os.POSIX_FADV_DONTNEED)
                        cmd=[b,"--profile",role,"--mode",mode,"--local","--format","json","--expect",token,base+path]
                        ds,m=measure(cmd,os.environ.copy())
                        d=ds[0]
                        assert d["ok"] and (mode=="static" or d.get("scripts")==1),d.get("error")
                        series.append(dict(page_ms=d["page_ms"],scripts=d.get("scripts",0),**m))
                    print(role,mode,"evict" if hint else "normal",statistics.median(r["elapsed_ms"] for r in series))
                    rows.append(dict(profile=role,mode=mode,path=path,eviction_hint=hint,samples=series))
    finally:
        s.shutdown()
        s.server_close()
        os.sched_setaffinity(0,old)
    return {"sha256":hashlib.sha256(Path(b).read_bytes()).hexdigest(),"trials":rows}

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--bin",default="./yian")
    parser.add_argument("--out",default="timing.json")
    parser.add_argument("--repeat",type=int,default=7)
    args=parser.parse_args()
    with tempfile.TemporaryDirectory() as td:
        res=run(args.bin,td,max(1,args.repeat))
    Path(args.out).write_text(json.dumps(res,indent=2)+"\n")

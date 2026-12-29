"""Record isolated CLI processes on loopback fixtures. No timing thresholds."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import runpy
import tempfile

bench = runpy.run_path(str(Path(__file__).with_name("bench.py")))


def environment():
    result = {"cpu_affinity": sorted(os.sched_getaffinity(0)), "kernel": platform.release(),
              "python": platform.python_version(), "machine": platform.machine()}
    for line in Path("/proc/self/cgroup").read_text().splitlines():
        if not line.startswith("0::/"):
            continue
        root = Path("/sys/fs/cgroup") / line[4:]
        for name in ("cpu.max", "memory.max", "memory.swap.max"):
            try:
                result[name] = (root / name).read_text().strip()
            except OSError:
                result[name] = None
    return result


def summary(samples):
    ms = sorted(s["elapsed_ms"] for s in samples[1:])
    return {"first_ms": samples[0]["elapsed_ms"], "warm_runs": len(ms),
            **{f"p{p}_ms": ms[math.ceil(len(ms) * p / 100) - 1] for p in (50, 95)},
            **{k: max(s[k] for s in samples) for k in ("tree_sample_kib", "worker_peak_kib")}}


def measure(binary, repeat, profile):
    binary = str(Path(binary).resolve(strict=True))
    report = {"binary_sha256": hashlib.sha256(Path(binary).read_bytes()).hexdigest(),
              "binary_bytes": Path(binary).stat().st_size, "environment": environment(),
              "profile": profile, "samples": {}, "summary": {},
              "method": "New process each trial. First per case reported separately. OS cache not flushed. "
                        "Warm percentiles use nearest rank. Whole UTF-8 JSON stdout counted in Unicode code points. "
                        "Sum of CLI and workers VmRSS sampled about every 1 ms, excludes test harness. "
                        "Short peaks may be missed and shared pages counted twice. Worker peak uses getrusage."}
    site, base = bench["server"]()
    try:
        with tempfile.TemporaryDirectory() as home:
            env = {"HOME": home, "PATH": os.defpath}
            for mode, count in (("static", 1), ("js", 1), ("static", 20), ("js", 20)):
                path, word = ("/inline", "内联就绪") if mode == "js" else ("/article", "第七页")
                name = f"{mode}-{count}"
                samples = report["samples"][name] = []
                args = [binary, "--local", "--profile", profile, "-j", "1", "--mode", mode,
                        "--format", "json", "--expect", word, "--", *([base + path] * count)]
                for _ in range(repeat + 1):
                    rows, item = bench["measure"](args, env)
                    passed = sum(r["ok"] and word in r.get("text", "") and r.get("scripts", 0) == int(mode == "js")
                                 for r in rows)
                    if item["code"] != 0 or passed != count or len(rows) != count:
                        raise RuntimeError(f"content check failed for {name}")
                    samples.append(dict(item, passed=passed))
                report["summary"][name] = summary(samples)
    finally:
        site.shutdown()
        site.server_close()
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--bin", default="./yian")
    parser.add_argument("--profile", default="muse", choices=["muse", "gemini", "dot"])
    parser.add_argument("--repeat", default=10, type=int)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if not 1 <= args.repeat <= 100:
        parser.error("choose 1 to 100 warm trials")
    result = measure(args.bin, args.repeat, args.profile)
    args.out.write_text(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result["summary"]))

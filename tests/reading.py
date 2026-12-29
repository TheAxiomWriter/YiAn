"""Check CLI document navigation on one generated reference manual. Loopback only."""
import argparse
import hashlib
import http.server
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile
import threading

environment = runpy.run_path(str(Path(__file__).with_name("measure.py")))["environment"]


def document():
    html = ['<script type="application/ld+json">PRIVATE</script>',
            '<nav><h1>PRIVATE</h1></nav><main>']
    for i in range(1, 31):
        html.append(f"<h2>Method {i}</h2><p>Method {i} returns code {400 + i}. "
                    f"The retry interval is {2*i} seconds.</p>")
        for j in range(1, 13):
            html.append(f"<p>Parameter {j} controls buffer {j} and accepts values between "
                        f"{i*j} and {i*j+100} bytes.</p>")
    html.append('<pre><code class="language-go">type Buffer int</code></pre>'
                '<table><tr><th>Value</th></tr><tr><td>int|string</td></tr></table>'
                '<dl><dt>TTL</dt><dd>Time to live</dd></dl></main>')
    return "".join(html).encode()


class Site(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        data = b"<main>No headings</main>" if self.path == "/empty" else document()
        if self.server.changed:
            data = data.replace(b"Method 21 returns code 421", b"Method 21 returns code 200")
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def run(binary, home, server, capture=None):
    site = "http://127.0.0.1:" + str(server.server_port)
    source = site + "/guide?PRIVATE=1#PRIVATE"
    env = {"HOME": home, "PATH": os.defpath}
    stats = {}

    def read(*args, status=0):
        done = subprocess.run([binary, "--local", *args], env=env, timeout=10, capture_output=True)
        if done.returncode != status:
            raise RuntimeError((args, done.returncode, done.stderr[:200]))
        return done.stdout.decode("utf-8")

    def sample(label, *args):
        raw = read("--format", "json", *args, source)
        if capture:
            (capture / (label + ".json")).write_text(raw, encoding="utf-8")
        row = json.loads(raw)
        assert row["ok"] and row["requests"] == 1
        stats[label] = dict(chars=len(raw), utf8_bytes=len(raw.encode()),
                            worker_peak_kib=row["worker_peak_kib"], wall_ms=row["wall_ms"])
        if label != "full":
            assert "PRIVATE" not in raw and row["url"] == row["final_url"] == site + "/guide"
        return row

    full = sample("full")
    outline = sample("outline", "--outline")
    assert len(outline["outline"]) == 30 and "text" not in outline
    assert outline["structured_data"] == ["json-ld"]
    target, = [h["index"] for h in outline["outline"] if h["title"] == "Method 21"]
    args = ["--section", str(target), "--if-content-sha256", outline["content_sha256"]]
    section = sample("section", *args)
    assert section["content_sha256"] == outline["content_sha256"]
    fact = "Method 21 returns code 421. The retry interval is 42 seconds."
    for row in (full, section):
        assert fact in row["text"] and "Parameter 12 controls buffer 12 and accepts values between 252 and 352 bytes." in row["text"]
    assert "Method 22" not in section["text"]
    assert stats["outline"]["chars"] + stats["section"]["chars"] < stats["full"]["chars"]

    server.changed = True
    stale = json.loads(read("--format", "json", *args, source, status=1))
    assert stale["error"] == "extract" and "text" not in stale
    server.changed = False
    seq = read("--outline", "--format", "jsonl", site + "/empty", source, status=1)
    assert [json.loads(line)["ok"] for line in seq.splitlines()] == [False, True]
    assert "PRIVATE" not in seq
    read("--section", "0", source, status=2)
    read("--outline", "--format", "md", source, status=2)
    legacy = read("--section", "30", "--format", "md", source)
    doc = read("--section", "30", "--format", "doc-md", source)
    assert "int|string" in legacy and "```go" not in legacy
    assert all(part in doc for part in ("```go", "| --- |", "int\\|string", "**TTL**"))
    return {"environment": environment(), "samples": stats, "target": target,
            "assertions_passed": True, "fixture_sha256": hashlib.sha256(document()).hexdigest(),
            "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest()}


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--bin", default="./yian")
    parser.add_argument("--out", type=Path)
    parser.add_argument("--capture", type=Path, help="new directory for three synthetic JSON outputs")
    opts = parser.parse_args()
    if opts.capture:
        opts.capture.mkdir(mode=0o700)
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Site) as server, tempfile.TemporaryDirectory() as home:
        server.changed = False
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            report = run(Path(opts.bin).resolve(strict=True), home, server, opts.capture)
        finally:
            server.shutdown()
            thread.join()
    if opts.out:
        opts.out.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps(report["samples"]))

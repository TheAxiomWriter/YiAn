import http.server
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
from urllib.parse import urlsplit


def check_batch(executable, jobs, baseline=False):
    hits = []
    fixture_errors = []
    slow_started = threading.Event()
    other_started = threading.Event()
    limited = "/limited"
    if jobs == 1:
        urls = [
            "http://entry.test/redirect",
            "http://entry.test/skipped-entry",
            "http://LIMITED.test.:8080/skipped-final",
            "http://other.test/continue",
        ]
        expected_paths = ["/redirect", limited, "/continue"]
        skipped = [1, 2]
        expected_status = [429, None, None, 200]
    else:
        urls = [
            "http://same.test/slow",
            "http://same.test/limited",
            "http://same.test/skip",
            "http://other.test/continue",
            "http://same.test/also-skip",
        ]
        expected_paths = ["/slow", limited, "/continue"]
        skipped = [2, 4]
        expected_status = [200, 429, None, 200, None]

    class Fixture(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_GET(self):
            destination = urlsplit(self.path)
            path = destination.path
            hits.append(path)
            status = 200
            if path == "/redirect":
                status = 302
            elif path == limited:
                if jobs == 2 and not slow_started.wait(5):
                    fixture_errors.append("parallel page did not start")
                status = 429
            elif path == "/slow":
                slow_started.set()
                if not other_started.wait(5):
                    fixture_errors.append("unrelated host blocked behind the slow page")
            elif path == "/continue":
                other_started.set()
            body = (b"Rate limited" if status == 429 else b"<main>read ok</main>")
            self.send_response(status)
            if status == 302:
                self.send_header("Location", "http://limited.test/limited")
            self.send_header("Content-Type", "text/html")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory(prefix="yian-rc2-429-") as trial:
                env = dict(PATH=os.defpath, LANG="C.UTF-8", HOME=trial, TMPDIR=trial,
                           HTTP_PROXY=f"http://127.0.0.1:{server.server_port}")
                proc = subprocess.run(
                    [
                        executable, "--batch", "-", "-j", str(jobs), "--format", "jsonl",
                        "--require-proxy",
                        "--timeout", "7s",
                    ],
                    input=("\n".join(urls) + "\n").encode(),
                    env=env, cwd=trial, capture_output=True, timeout=18,
                )
        finally:
            server.shutdown()
            thread.join()
    if fixture_errors or proc.returncode != 1:
        raise AssertionError((fixture_errors, proc.returncode, proc.stdout, proc.stderr))
    rows = [json.loads(line) for line in proc.stdout.splitlines()]
    assert [row["url"] for row in rows] == urls, rows
    if baseline:
        assert sorted(hits) == sorted(expected_paths + [urlsplit(urls[i]).path for i in skipped]), hits
    else:
        assert sorted(hits) == sorted(expected_paths), hits
        assert [row.get("status") for row in rows] == expected_status, rows
        for i in skipped:
            row = rows[i]
            assert not row["ok"] and row["error"] == "skipped" and row["detail"] == "rate_limited", row
            assert row["requests"] == 0 and row.get("proxied_requests", 0) == 0, row
    print(json.dumps({"jobs": jobs, "baseline": baseline, "hits": hits,
                      "errors": [row.get("error") for row in rows]}, ensure_ascii=False))


if __name__ == "__main__":
    test_binary = Path(sys.argv[1]).resolve(strict=True)
    for count in (1, 2):
        check_batch(str(test_binary), count, baseline=(len(sys.argv) > 2 and sys.argv[2] == "--baseline"))

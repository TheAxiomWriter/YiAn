"""Offline PTY regressions. Only synthetic fields, no user terminal."""
import contextlib
import json
import os
from pathlib import Path
import pty
import select
import signal
import termios
import time
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

BIN = Path(__file__).resolve().parents[1] / "yian"


class Site(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path == "/":
            doc = '<form action="/after"><input name="test"></form>'
        else:
            doc = '<main><p id="target">OK</p><p>OTHER</p></main><form><input name="search"></form>'
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(doc.encode())


class TTY(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # Keep the PTY parent single-threaded when forkpty() is called.
        with HTTPServer(("127.0.0.1", 0), Site) as site:
            cls.url = f"http://127.0.0.1:{site.server_port}/"
            cls.server_pid = os.fork()
            if not cls.server_pid:
                try:
                    site.serve_forever()
                finally:
                    os._exit(0)

    @classmethod
    def tearDownClass(cls):
        os.kill(cls.server_pid, signal.SIGTERM)
        os.waitpid(cls.server_pid, 0)

    def interact(self, keys, *extra):
        pid, fd = pty.fork()
        if not pid:
            os.execve(BIN, [str(BIN), "--interactive", "--local", "--timeout", "8s",
                            "--format", "json", *extra, self.url], {"PATH": os.defpath, "LANG": "C.UTF-8"})
        buf = b""
        try:
            deadline = time.monotonic() + 12
            while time.monotonic() < deadline:
                if not select.select([fd], [], [], 5)[0]:
                    self.fail("TTY prompt did not arrive")
                try:
                    part = os.read(fd, 4096)
                except OSError:
                    break
                if not part:
                    break
                buf += part
                if keys and buf.endswith(b"> "):
                    # Wait until ReadPassword actually disabled echo.
                    while termios.tcgetattr(fd)[3] & termios.ECHO:
                        self.assertLess(time.monotonic(), deadline)
                        time.sleep(.002)
                    key = keys.pop(0)
                    os.write(fd, key if key == b"\x03" else key + b"\n")
            self.assertFalse(keys)
            self.assertTrue(termios.tcgetattr(fd)[3] & termios.ECHO)
            return json.loads(next(s[s.index(b'{"'):] for s in buf.splitlines() if b'{"' in s))
        finally:
            os.close(fd)
            with contextlib.suppress(ChildProcessError, ProcessLookupError):
                if os.waitpid(pid, os.WNOHANG) == (0, 0):
                    os.kill(pid, signal.SIGKILL)
                    os.waitpid(pid, 0)

    def test_selection_restored(self):
        row = self.interact([b"0", b"sample", b"yes"], "--select", "#target", "--expect", "OK")
        self.assertTrue(row["ok"])
        self.assertEqual(row["text"], "OK")

    def test_accept_page_with_search(self):
        row = self.interact([b"0", b"sample", b"yes", b"d"])
        self.assertTrue(row["ok"])
        self.assertIn("OK", row["text"])

    def test_interrupt_restores_echo(self):
        self.assertFalse(self.interact([b"\x03"])["ok"])


if __name__ == "__main__":
    unittest.main()

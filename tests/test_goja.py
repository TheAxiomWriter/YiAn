"""Exercise the release metadata guard without executing a page or loading JS."""
from pathlib import Path
import runpy
import unittest

guard = runpy.run_path(str(Path(__file__).resolve().parents[1] / "scripts/check_goja.py"))
PIN = {"Path": guard["MODULE"], "Version": guard["VERSION"], "Sum": guard["CHECKSUM"]}


class GojaBuildInfo(unittest.TestCase):
    def test_linked_module(self):
        guard["check"]({"Deps": [{"Path": "example.org/other"}, PIN]})

    def test_invalid_build_metadata(self):
        for deps in ([], [PIN, PIN], [dict(PIN, Replace={"Path": "./local"})],
                     [dict(PIN, Version="v0.0.0-20261122121755-dcce7f63c23a")],
                     [dict(PIN, Sum="")]):
            with self.subTest(deps=deps), self.assertRaises(ValueError):
                guard["check"]({"Deps": deps})


if __name__ == "__main__":
    unittest.main()

"""Offline check of the actual Goja module linked into the Linux release."""
import json
import sys

MODULE = "github.com/dop251/goja"
# Reviewed descendant of 35fdc4b88e39 (GHSA-943p-h5rg-xv8p). A pseudo-version
# timestamp alone cannot prove ancestry. Review both values on each update.
VERSION = "v0.0.0-20261224144934-61795315d335"
CHECKSUM = "h1:ZIsg2hp/jSOp2qw3oG9EQckc9kJhpE24/BOyx79tnsU="


def check(info):
    matches = [m for m in info.get("Deps") or [] if m.get("Path") == MODULE]
    if len(matches) != 1:
        raise ValueError("expected exactly one Goja dependency")
    dep = matches[0]
    if dep.get("Replace") is not None:
        raise ValueError("unexpected Goja module replacement")
    if (dep.get("Version"), dep.get("Sum")) != (VERSION, CHECKSUM):
        raise ValueError("review the new Goja revision and checksum before packaging")


if __name__ == "__main__":
    try:
        check(json.load(sys.stdin))
    except (ValueError, AttributeError, TypeError) as err:
        sys.exit(f"Goja build metadata check failed: {err}")
    print(f"Verified {MODULE} {VERSION}")

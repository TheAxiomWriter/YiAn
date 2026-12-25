"""Pack the tested Linux amd64 executable without reading the working tree wholesale."""
import argparse
import gzip
import hashlib
import io
from pathlib import Path
import tarfile

ROOT = Path(__file__).resolve().parents[1]
NAME = "yian-linux-amd64.tar.gz"
INCLUDE = (
    "restore.sh", "LICENSE", "README.md", "README.en.md", "CLI.md", "DESIGN.md",
    "SECURITY.md", "DEPENDENCIES.md", "THIRD_PARTY.txt", "BENCHMARKS.md",
    "CHANGELOG.md", "CONTRIBUTING.md", "docs/banner.svg",
    "tests/bench.py", "tests/proxy.py", "tests/public.py", "tests/timing.py",
)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def package(binary, out):
    data = binary.read_bytes()
    if data[:6] != b"\x7fELF\x02\x01" or data[18:20] != b"\x3e\x00":
        raise SystemExit("expected a 64-bit little-endian x86 ELF file")
    files = {"yian": data, **{name: (ROOT / name).read_bytes() for name in INCLUDE}}
    files["SHA256SUMS"] = "".join(
        f"{digest(body)}  {name}\n" for name, body in sorted(files.items())
    ).encode()
    out.mkdir(parents=True, exist_ok=True)
    archive = out / NAME
    with archive.open("wb") as fp:
        with gzip.GzipFile(filename="", mode="wb", mtime=0, fileobj=fp) as gz:
            with tarfile.open(fileobj=gz, mode="w", format=tarfile.USTAR_FORMAT) as bundle:
                for name, body in sorted(files.items()):
                    entry = tarfile.TarInfo("yian-portable/" + name)
                    entry.mode = 0o755 if name in ("yian", "restore.sh") else 0o644
                    entry.size = len(body)
                    bundle.addfile(entry, io.BytesIO(body))
    line = f"{digest(archive.read_bytes())}  {NAME}\n"
    (out / "SHA256SUMS.txt").write_bytes(line.encode("ascii"))
    print(line, end="")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--bin", type=Path, default=ROOT / "yian")
    parser.add_argument("--out", type=Path, default=ROOT / "dist")
    args = parser.parse_args()
    package(args.bin, args.out)

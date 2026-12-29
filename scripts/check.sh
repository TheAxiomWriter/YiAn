#!/bin/sh
# Offline release checks. Run sh build.sh first.
set -eu
cd "$(dirname "$0")/.."
python3 -I -B tests/test_goja.py
python3 -I -B tests/interactive.py
go version -m -json ./yian | python3 -I -B scripts/check_goja.py
mkdir -p dist
python3 -I -B tests/reading.py --bin ./yian --out dist/reading.json
for preset in muse gemini dot; do
    python3 -B tests/bench.py --bin ./yian --profile "$preset" --repeat 7 --out "dist/$preset.json"
done
python3 -B tests/proxy.py --bin ./yian --out dist/proxy-check.json
python3 -B scripts/package.py
(
    cd dist
    sha256sum -c SHA256SUMS.txt
    testdir=$(mktemp -d)
    trap 'rm -rf -- "$testdir"' EXIT
    tar -xzf yian-linux-amd64.tar.gz -C "$testdir"
    cd "$testdir/yian-portable"
    for preset in muse gemini dot; do
        sh restore.sh "$preset"
        "./yian-$preset" --config | grep -q "\"profile\":\"$preset\""
    done
)

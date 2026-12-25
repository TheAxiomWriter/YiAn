#!/bin/sh
# In-place, no package manager, no PATH changes, no account import.
set -eu
cd "$(dirname "$0")"
if [ "$(uname -s)" != Linux ] || [ "$(uname -m)" != x86_64 ]; then
    echo '易安 YiAn 需要 Linux x86_64' >&2
    exit 2
fi
case "${1-}" in
    muse|gemini|dot) profile=$1 ;;
    *) echo '用法  sh restore.sh muse|gemini|dot [--test]' >&2; exit 2 ;;
esac
if [ "$#" -gt 2 ] || { [ "$#" -eq 2 ] && [ "$2" != --test ]; }; then
    echo '用法  sh restore.sh muse|gemini|dot [--test]' >&2; exit 2
fi
unset YIAN_PROFILE
sha256sum -c --quiet SHA256SUMS
[ -x yian ] || chmod u+x yian
aliasfile="yian-$profile"
if [ -L "$aliasfile" ]; then
    [ "$(readlink "$aliasfile")" = yian ] || { echo '已有其他同名链接，停止。' >&2; exit 1; }
elif [ -e "$aliasfile" ]; then
    echo '已有同名文件，停止。' >&2
    exit 1
else
    ln -s yian "$aliasfile"
fi
"./$aliasfile" --version
"./$aliasfile" --config
printf '就绪，调用路径为 %s/%s\n' "$PWD" "$aliasfile"
if [ "$#" -eq 2 ]; then
    python3 -B tests/bench.py --profile "$profile" --repeat 7 --bin ./yian --out "./bench-$profile.json"
    if command -v openssl >/dev/null 2>&1; then
        python3 -B tests/proxy.py --bin ./yian --out ./proxy-check.json
    fi
fi

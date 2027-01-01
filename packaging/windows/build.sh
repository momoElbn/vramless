#!/usr/bin/env bash
# build.sh: the Windows installers, one for x64 and one for arm64.
#
# Usage: packaging/windows/build.sh <version, as v0.6.0> <out dir>
#
# It needs makensis (apt-get install nsis; $MAKENSIS says where another one is).
# The installers aren't signed: Windows then says that it doesn't know the
# publisher (docs/install.md).
set -euo pipefail

version=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
number=$(sed -E 's/^v?([0-9]+\.[0-9]+\.[0-9]+).*/\1/' <<<"$version")
[[ $number =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "build.sh: $version isn't a version" >&2; exit 1; }

# native is a path as makensis wants it, when this is Git Bash on Windows.
native() { if command -v cygpath >/dev/null; then cygpath -w "$1"; else echo "$1"; fi; }
slash=/
if command -v cygpath >/dev/null; then slash="\\"; fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
"$here/details.sh" "$version"
one() { # <goarch> <the name people know it by>
  "$here/../build.sh" windows "$1" "$version" "$work/$1"
  "${MAKENSIS:-makensis}" -V2 "-DVERSION=${version#v}" "-DNUMBER=$number" "-DSLASH=$slash" "-DSOURCE=$(native "$work/$1")" \
    "-DICON=$(native "$here/vramless.ico")" "-DOUT=$(native "$out/Vramless-Windows-$2-Setup.exe")" "$(native "$here/vramless.nsi")"
}
one amd64 x64 &
x64=$!
one arm64 arm64
wait "$x64"
ls -l "$out"

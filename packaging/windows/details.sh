#!/usr/bin/env bash
# details.sh: gives the Windows programs their name, version and icon, which Windows
# shows in a file's properties and an antivirus in its messages.
#
# Usage: packaging/windows/details.sh <version, as v0.6.0>
#
# It writes the rsrc_windows_*.syso files that `go build` takes in. The ones in the
# repository have no version: a release runs this before it builds.
set -euo pipefail

number=$(sed -E 's/^v?([0-9]+\.[0-9]+\.[0-9]+).*/\1/' <<<"$1")
[[ $number =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "details.sh: $1 isn't a version" >&2; exit 1; }
cd "$(dirname "$0")/../.."
for program in vramless vramless-app; do
  GOOS='' GOARCH='' go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64,arm64 --out "cmd/$program/rsrc" \
    --icon internal/notify/windows/vramless.png --manifest gui --product-name Vramless --file-description Vramless \
    --original-filename "$program.exe" --copyright "The Vramless authors, Apache License 2.0" \
    --product-version "$number.0" --file-version "$number.0"
done
# These four files don't make a release's programs say that they were built from
# changed sources.
if [[ -n ${CI:-} ]]; then git update-index --skip-worktree cmd/vramless/rsrc_windows_*.syso cmd/vramless-app/rsrc_windows_*.syso; fi

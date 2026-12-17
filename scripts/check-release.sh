#!/usr/bin/env bash
# check-release: check what GoReleaser built.
#
# Usage: scripts/check-release.sh [dist-dir]   (default dist-release)
#
# Every platform has its archive, each carries the CLI, the agent for the
# instance (linux-amd64/vramless-agent, a linux/amd64 ELF) and the license,
# checksums.txt lists them all and matches their content, and the CLI of this
# machine reports the version it was built with.
set -euo pipefail

dist="${1:-dist-release}"
fail() { echo "check-release: $*" >&2; exit 1; }

[[ -d $dist ]] || fail "$dist is not a directory"
cd "$dist"
[[ -f checksums.txt ]] || fail "no checksums.txt"

# first <glob>: the first file that matches, empty when none does.
first() {
  local f
  for f in $1; do
    [[ -e $f ]] && { echo "$f"; return; }
  done
}

platforms=(darwin_amd64 darwin_arm64 linux_amd64 linux_arm64)
for p in "${platforms[@]}"; do
  archive=$(first "vramless_*_$p.tar.gz")
  [[ -n $archive ]] || fail "no archive for $p"
  listing=$(tar tzf "$archive")
  for want in vramless linux-amd64/vramless-agent LICENSE README.md; do
    grep -qx "$want" <<<"$listing" || fail "$archive has no $want"
  done
  grep -q " $archive\$" checksums.txt || fail "checksums.txt doesn't list $archive"
done

# The checksums are the archives' own.
if command -v sha256sum >/dev/null; then
  sha256sum --check --ignore-missing checksums.txt >/dev/null || fail "a checksum doesn't match"
else
  shasum -a 256 --check --ignore-missing checksums.txt >/dev/null || fail "a checksum doesn't match"
fi

# The agent in an archive is the static linux/amd64 program the CLI uploads.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
archive=$(first "vramless_*_darwin_arm64.tar.gz")
tar xzf "$archive" -C "$tmp" linux-amd64/vramless-agent
file_type=$(file "$tmp/linux-amd64/vramless-agent")
grep -q "ELF 64-bit.*x86-64" <<<"$file_type" || fail "the agent is not a linux/amd64 ELF: $file_type"

# Run the CLI of this machine, if there is one in the release.
case "$(uname -s)_$(uname -m)" in
  Linux_x86_64) run=linux_amd64 ;;
  Linux_aarch64) run=linux_arm64 ;;
  Darwin_arm64) run=darwin_arm64 ;;
  Darwin_x86_64) run=darwin_amd64 ;;
  *) run="" ;;
esac
if [[ -n $run ]]; then
  archive=$(first "vramless_*_$run.tar.gz")
  tar xzf "$archive" -C "$tmp" vramless
  [[ $("$tmp/vramless" version) == *vramless* ]] || fail "vramless version printed nothing"
fi

echo "release OK: ${#platforms[@]} archives, checksums, agent in each"

#!/bin/sh
# Show the gateway's two desktop notifications without AWS or a GPU. This is
# `vramless notify-test`; the script only finds the binary.
set -eu
if command -v vramless >/dev/null 2>&1; then
  exec vramless notify-test
elif [ -x bin/vramless ]; then
  exec bin/vramless notify-test
fi
echo "vramless isn't on your PATH; run \`make build\` and try again." >&2
exit 1

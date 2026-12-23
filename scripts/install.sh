#!/bin/sh
# Install the CLI, the daemon and the Rex extension from this checkout.
# The service runs a packed copy of the daemon. It does not run this checkout.
set -eu

usage() {
  echo "usage: scripts/install.sh [--no-restart] [--no-rex] [--force]" >&2
  echo "  PREFIX selects the install root. The default is ~/.local." >&2
  exit 2
}

restart=1
extension=1
force=0
for arg in "$@"; do
  case $arg in
    --no-restart) restart=0 ;;
    --no-rex) extension=0 ;;
    --force) force=1 ;;
    *) usage ;;
  esac
done

cd "$(dirname "$0")/.."
prefix=${PREFIX:-$HOME/.local}
bin=$prefix/bin
lib=$prefix/lib/workgraphd
cache=${XDG_CACHE_HOME:-$HOME/.cache}/workgraph
job="gui/$(id -u)/com.workgraph.workgraphd"

# Restart the service only when it runs the daemon in this prefix.
service=0
if [ "$restart" = 1 ] && command -v launchctl >/dev/null 2>&1 &&
  launchctl print "$job" 2>/dev/null | grep -qF "$lib/bin/workgraphd"; then
  service=1
fi

# Use the new client even on upgrades. Older clients omitted project PR
# reviews. Check after building and again before interrupting any workers.
check_idle() {
  if [ "$force" = 1 ]; then return; fi
  running=$("$1" status --json 2>/dev/null |
    python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["taskCapacity"]["running"]+d["running"]+d["activeReviews"])' 2>/dev/null || echo unknown)
  if [ "$running" != 0 ]; then
    echo "Work in progress on this host ($running). Wait, or use --force." >&2
    exit 1
  fi
}

# Build each part before the installed files change.
mkdir -p "$cache" "$bin" "$lib"
go build -trimpath -o "$cache/workg" ./workg
package=$(cd workgraphd && npm pack --silent --pack-destination "$cache" | tail -n 1)
if [ "$service" = 1 ]; then check_idle "$cache/workg"; fi

# tar adds and replaces files. A file that left the source stays on disk.
tar -xzf "$cache/$package" -C "$lib" --strip-components=1
if [ ! -d "$lib/node_modules" ] || ! cmp -s workgraphd/package-lock.json "$lib/package-lock.json"; then
  cp workgraphd/package-lock.json "$lib/package-lock.json"
  (cd "$lib" && npm ci --omit=dev --silent)
fi
mv "$cache/workg" "$bin/workg"

if [ "$service" = 1 ]; then
  check_idle "$bin/workg"
  launchctl kickstart -k "$job"
  # The next step reads the host. Wait until the new daemon answers.
  tries=0
  until "$bin/workg" status --json >/dev/null 2>&1; do
    tries=$((tries + 1))
    if [ "$tries" -ge 60 ]; then
      echo "The service did not answer in 30 seconds. Check it, then run workg rex install." >&2
      exit 1
    fi
    sleep 0.5
  done
fi
if [ "$extension" = 1 ]; then
  "$bin/workg" rex install
fi

echo "Installed workg and workgraphd in $prefix from $(git rev-parse --short HEAD 2>/dev/null || echo "this checkout")."
if [ "$service" = 1 ]; then
  echo "The service started again."
else
  echo "The service did not start again."
fi

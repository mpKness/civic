#!/usr/bin/env bash
# Run civic locally in Docker: update the code, rebuild the image, and serve
# the web UI on http://localhost:8080. Data lives in the civic-data volume.
#
#   scripts/run-local.sh              pull, build, serve
#   scripts/run-local.sh --reparse    also re-run the parsers over stored pages first
#   scripts/run-local.sh --setup      reparse and rebuild the catalog first (about 15 minutes)
#
# Run with --help for every option.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: scripts/run-local.sh [options]

  --reparse     run `civic reparse` before serving (after pulling parser changes)
  --catalog     run `civic catalog` before serving (about 15 minutes; needed once)
  --setup       both of the above
  --no-pull     skip `git pull`
  --no-build    skip `docker build`
  --port N      serve on 127.0.0.1:N instead of 8080
  -h, --help    show this help

Stop the server with Ctrl-C. If a crawl is running in the app, let it finish
or stop it before running with --reparse or --catalog.
USAGE
}

reparse=false
catalog=false
pull=true
build=true
port=8080

while [ $# -gt 0 ]; do
  case "$1" in
    --reparse) reparse=true ;;
    --catalog) catalog=true ;;
    --setup) reparse=true; catalog=true ;;
    --no-pull) pull=false ;;
    --no-build) build=false ;;
    --port)
      [ $# -ge 2 ] || { echo "--port needs a number" >&2; exit 2; }
      port="$2"; shift ;;
    --port=*) port="${1#--port=}" ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

case "$port" in
  ''|*[!0-9]*) echo "--port needs a number, got: $port" >&2; exit 2 ;;
esac

# Work from the repository root, wherever the script is called from.
cd "$(dirname "$0")/.."

image=civic
volume=civic-data
# Pass CIVIC_USER_AGENT through when it is set, so crawls identify you.
env_args=()
if [ -n "${CIVIC_USER_AGENT:-}" ]; then
  env_args=(-e "CIVIC_USER_AGENT=$CIVIC_USER_AGENT")
fi

civic() {
  docker run --rm -v "$volume:/data" "${env_args[@]}" "$image" "$@"
}

step() { printf '\n==> %s\n' "$*"; }

if $pull; then
  step "git pull"
  git pull --ff-only
fi

if $build; then
  version=$(git describe --always --dirty 2>/dev/null || echo dev)
  step "docker build -t $image . (version $version)"
  docker build --build-arg CIVIC_VERSION="$version" -t "$image" .
fi

if $reparse; then
  step "civic reparse"
  civic reparse
fi

if $catalog; then
  step "civic catalog (about 15 minutes)"
  civic catalog
fi

step "civic serve on http://localhost:$port (Ctrl-C to stop)"
exec docker run --rm -p "127.0.0.1:$port:8080" -v "$volume:/data" "${env_args[@]}" "$image" serve

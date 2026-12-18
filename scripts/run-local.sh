#!/usr/bin/env bash
# Run civic locally in Docker: update the code, rebuild the image, and serve
# the web UI on http://localhost:8080. Data lives in the civic-data volume.
#
#   scripts/run-local.sh              pull, build, serve
#   scripts/run-local.sh --reparse    also re-run the parsers over stored pages first
#   scripts/run-local.sh --setup      reparse, rebuild the catalog and download boundaries first (about 15 minutes)
#   scripts/run-local.sh --boundaries download district/neighborhood boundaries ("Find your district")
#   scripts/run-local.sh --set-password   choose a new admin password
#
# Run with --help for every option.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: scripts/run-local.sh [options]

  --reparse     run `civic reparse` before serving (after pulling parser changes)
  --catalog     run `civic catalog` before serving (about 15 minutes; needed once)
  --boundaries  run `civic boundaries` before serving (turns on "Find your district")
  --setup       all three of the above
  --no-pull     skip `git pull`
  --no-build    skip `docker build`
  --port N      serve on 127.0.0.1:N instead of 8080
  --set-password  choose a new admin password before serving
  -h, --help    show this help

Admin sign-in: the first run asks for an admin password and keeps only its
hash, in .civic-admin-hash (ignored by git). Sign in from the "Admin sign-in"
link at the bottom of any page to use Crawls, Review and Status. If
CIVIC_ADMIN_PASSWORD_HASH is set in your environment, it is used instead.

Stop the server with Ctrl-C. If a crawl is running in the app, let it finish
or stop it before running with --reparse or --catalog.
USAGE
}

reparse=false
catalog=false
boundaries=false
pull=true
build=true
port=8080
set_password=false

while [ $# -gt 0 ]; do
  case "$1" in
    --reparse) reparse=true ;;
    --catalog) catalog=true ;;
    --boundaries) boundaries=true ;;
    --setup) reparse=true; catalog=true; boundaries=true ;;
    --no-pull) pull=false ;;
    --no-build) build=false ;;
    --port)
      [ $# -ge 2 ] || { echo "--port needs a number" >&2; exit 2; }
      port="$2"; shift ;;
    --port=*) port="${1#--port=}" ;;
    --set-password) set_password=true ;;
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

if $boundaries; then
  step "civic boundaries"
  civic boundaries
fi

# Councilor headshots: fetched once, then kept in the database.
step "civic photos"
civic photos || echo "civic photos failed; run it again later" >&2

# Places on the page -> suggested districts and neighborhoods (looks new
# addresses up once; earlier answers are kept in the database).
if $reparse || $boundaries; then
  step "civic places suggest"
  civic places suggest || echo "civic places suggest failed; run it again later" >&2
fi

# Admin password: keep only its hash, never the password itself.
hash_file=.civic-admin-hash
choose_password() {
  local pw pw2
  if [ ! -t 0 ]; then
    echo "Not running in a terminal, so no admin password can be asked for; run scripts/run-local.sh --set-password." >&2
    return 1
  fi
  step "Choose the admin password (at least 12 characters; it isn't shown or stored, only its hash)"
  while :; do
    read -rsp "Admin password: " pw; echo
    read -rsp "Again: " pw2; echo
    if [ "$pw" != "$pw2" ]; then echo "They don't match. Try again." >&2; continue; fi
    if [ "${#pw}" -lt 12 ]; then echo "Use at least 12 characters." >&2; continue; fi
    break
  done
  local hash
  hash=$(printf '%s\n' "$pw" | docker run --rm -i "$image" hash-password 2>/dev/null) || { echo "civic hash-password failed" >&2; return 1; }
  (umask 077; printf '%s\n' "$hash" > "$hash_file")
  echo "Saved the password hash in $hash_file."
}

admin_hash="${CIVIC_ADMIN_PASSWORD_HASH:-}"
if [ -z "$admin_hash" ]; then
  if $set_password || [ ! -s "$hash_file" ]; then
    choose_password || true
  fi
  if [ -s "$hash_file" ]; then
    admin_hash=$(cat "$hash_file")
  fi
fi
serve_env=("${env_args[@]}")
if [ -n "$admin_hash" ]; then
  serve_env+=(-e "CIVIC_ADMIN_PASSWORD_HASH=$admin_hash")
else
  echo "No admin password set: Crawls, Review and Status will be unavailable." >&2
fi

step "civic serve on http://localhost:$port (Ctrl-C to stop)"
exec docker run --rm -p "127.0.0.1:$port:8080" -v "$volume:/data" "${serve_env[@]}" "$image" serve

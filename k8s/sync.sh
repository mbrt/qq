#!/bin/sh
# Keeps a clone of a git repository up to date: sync.sh <url> <directory>
#
# The files change only under an exclusive flock on .git. qq holds a shared one
# while it scans (internal/scanner/lock.go), so it never sees half an update.
#
# For a private repository, use an https URL and set GIT_TOKEN.
set -u
url=$1
dir=$2
trap 'exit 0' TERM INT

# Fail instead of asking for a password.
export GIT_TERMINAL_PROMPT=0
# Give up on a transfer that stalls for a minute.
export GIT_HTTP_LOW_SPEED_LIMIT=1000 GIT_HTTP_LOW_SPEED_TIME=60
if [ -n "${GIT_TOKEN:-}" ]; then
  # git runs this helper when the server asks for a login, so the token never
  # appears in the arguments of a process or in .git/config.
  export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=credential.helper
  export GIT_CONFIG_VALUE_0='!f() { echo username=x-access-token; echo "password=$GIT_TOKEN"; }; f'
fi

clone() {
  rm -rf "$dir.new" &&
    git clone --quiet --depth 1 "$url" "$dir.new" &&
    mv "$dir.new" "$dir"
}

# Unlike a pull, this also follows a rewritten history. It touches only the
# files that differ, so the others keep their modification time. Nothing else
# writes to the clone: under the flock, an index.lock comes from a crash.
update() {
  git -C "$dir" fetch --quiet --depth 1 origin HEAD &&
    flock "$dir/.git" sh -c '
      rm -f "$1/.git/index.lock" && git -C "$1" reset --quiet --hard FETCH_HEAD
    ' sh "$dir"
}

while true; do
  wait=300
  if [ -d "$dir/.git" ]; then
    update || echo "update of $url failed, retrying in ${wait}s" >&2
  elif ! clone; then
    wait=10
    echo "clone of $url failed, retrying in ${wait}s" >&2
  fi
  # A background sleep lets the shell handle signals immediately.
  sleep "$wait" &
  wait $!
done

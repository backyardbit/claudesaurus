#!/bin/sh
# Sent to another machine by a chat that wants to start a subagent there, and run in a pane of
# that machine: host-check.sh REQUIRED RESULT. It writes to RESULT, as JSON, whether the
# Claudesaurus here is at least version REQUIRED: {"ok":true,"version":…,"updated":…} or
# {"ok":false,"reason":…}.
required=$1
result=$2

if ! command -v claudesaurus >/dev/null 2>&1; then
  printf '%s' '{"ok":false,"reason":"Claudesaurus is not installed there"}' > "$result"
  exit 0
fi

# A Go build of Claudesaurus checks itself when asked this way, updates itself if it has to,
# and writes the result. One that does not know the entry (the TypeScript app, or an older
# build) sees --version, prints its version and stops.
printed=$(CLAUDESAURUS_ENTRY=host-check claudesaurus --version "$required" "$result" 2>/dev/null)
if [ -s "$result" ]; then
  exit 0
fi

version=$(printf '%s\n' "$printed" | tail -n 1)
case "$version" in
  *[!0-9.]* | "" | .* | *. | *..*) version=$(claudesaurus --version 2>/dev/null | tail -n 1) ;;
esac
case "$version" in
  *[!0-9.]* | "" | .* | *. | *..*)
    printf '%s' '{"ok":false,"reason":"Claudesaurus is not installed there"}' > "$result"
    exit 0
    ;;
esac

# Is $1 at least $2, as versions of three numbers?
at_least() {
  old_ifs=$IFS
  IFS=.
  set -- $1 $2
  IFS=$old_ifs
  [ "$1" -gt "$4" ] && return 0
  [ "$1" -lt "$4" ] && return 1
  [ "$2" -gt "$5" ] && return 0
  [ "$2" -lt "$5" ] && return 1
  [ "$3" -ge "$6" ]
}

if at_least "$version" "$required"; then
  printf '{"ok":true,"version":"%s","updated":false}' "$version" > "$result"
else
  printf '{"ok":false,"reason":"it has %s, and a Claudesaurus that old cannot be updated from another machine; update it there"}' "$version" > "$result"
fi

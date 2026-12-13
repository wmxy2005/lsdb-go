#!/bin/sh
set -eu

if [ "$#" -ne 2 ] || [ "$1" != "--path" ] || [ -z "$2" ]; then
  echo "path is required" >&2
  exit 1
fi
command -v xdg-open >/dev/null 2>&1 || { echo "xdg-open is unavailable" >&2; exit 1; }
# Detach the opener and its output so the API does not wait for playback to end.
xdg-open "$2" >/dev/null 2>&1 &

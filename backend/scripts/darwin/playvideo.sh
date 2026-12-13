#!/bin/sh
set -eu

if [ "$#" -ne 2 ] || [ "$1" != "--path" ] || [ -z "$2" ]; then
  echo "path is required" >&2
  exit 1
fi
open "$2"

#!/bin/sh
set -eu

path=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --path)
      path="${2:-}"
      shift 2
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

if [ -z "$path" ]; then
  echo "path is required" >&2
  exit 1
fi

xdg-open "$path"

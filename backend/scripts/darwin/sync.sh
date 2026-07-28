#!/bin/sh
set -eu

base=""
category=""
item=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    --base)
      base="${2:-}"
      shift 2
      ;;
    --category)
      category="${2:-}"
      shift 2
      ;;
    --item)
      item="${2:-}"
      shift 2
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

if [ -z "$base" ] || [ -z "$item" ]; then
  echo "base and item are required" >&2
  exit 1
fi

echo "sync is not configured on darwin (base=$base category=$category item=$item)" >&2
exit 1

#!/bin/sh
set -eu

# Debian passes an action; RPM passes the number of installs remaining.
case "${1:-}" in
  remove|purge|0) ;;
  *) exit 0 ;;
esac

if command -v systemctl >/dev/null 2>&1; then
  systemctl stop cohesion.service >/dev/null 2>&1 || true
  systemctl disable cohesion.service >/dev/null 2>&1 || true
fi

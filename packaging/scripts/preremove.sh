#!/bin/sh
# Before the package's files are removed. $1 is 0 when the package is
# erased, and 1 or more when an upgrade or downgrade replaces it.
set -e
if [ "$1" -eq 0 ]; then
  systemctl --no-reload disable --now horizon.service >/dev/null 2>&1 || :
fi

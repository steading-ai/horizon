#!/bin/sh
# After the old package's files are removed. $1 is 0 when the package is
# erased, and 1 or more when an upgrade or downgrade replaced it.
set -e
systemctl daemon-reload >/dev/null 2>&1 || :
if [ "$1" -ge 1 ]; then
  # A running service moves to the new binary, whose ExecStartPre
  # migrates the schema; a stopped one stays stopped. rpm runs the replaced
  # package's script, so this is what the installed version does when
  # another replaces it. The restart waits for the service to be ready, so
  # the transaction ends with it running or failed.
  systemctl try-restart horizon.service >/dev/null 2>&1 || :
fi

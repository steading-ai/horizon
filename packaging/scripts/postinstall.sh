#!/bin/sh
# After the package's files are in place, on every install and upgrade.
# $1 is 1 on a first install and 2 or more on an upgrade or downgrade.
set -e

# The account and the socket directory, which the unit needs and no file
# in the package is owned by. A failure does not stop the install, but is
# said, since the unit cannot start without them.
systemd-sysusers horizon.conf >/dev/null || echo "horizon: could not create the horizon account; see systemd-sysusers" >&2
systemd-tmpfiles --create horizon.conf >/dev/null || echo "horizon: could not create /run/horizon; see systemd-tmpfiles" >&2

if [ "$1" -eq 1 ]; then
  # The settings file, written once and never again: the package does not
  # own it, so no upgrade changes it and removing the package keeps it.
  if [ ! -e /etc/horizon/env ] && [ ! -L /etc/horizon/env ]; then
    (umask 077 && printf '%s\n' '# Settings for horizon.service, one KEY=value per line. See /usr/share/doc/horizon/env.example for a commented template.' >/etc/horizon/env)
    chown root:root /etc/horizon/env
    chmod 0600 /etc/horizon/env
  fi
fi
# A first install enables and starts nothing; an upgrade's restart is
# postremove.sh's, once the old package is gone.
systemctl daemon-reload >/dev/null 2>&1 || :

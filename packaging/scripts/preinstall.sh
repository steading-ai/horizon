#!/bin/sh
# Before the package's files are laid down. $1 is 1 on a first install and
# 2 or more on an upgrade or downgrade.
#
# It creates the horizon account first, so that files and directories can
# be owned by it as they land. The fragment is inlined because
# packaging/sysusers.d/horizon.conf is not installed yet at this point;
# --replace= makes systemd-sysusers treat the two as one.
#
# On an upgrade or a downgrade it then has the installed binary snapshot
# the database before this package's binary can migrate it, and fails when
# the snapshot fails, so that nothing of this package is installed and the
# installed release keeps running. See docs/adrs/012-releases-follow-the-suite.md,
# "Before an upgrade migrates".
#
# The build renders this file into dist/packaging/ with the two values below
# written in; see the Makefile. They are this package's version and the
# newest migration its binary carries.
set -e
printf '%s\n' 'u horizon - "horizon service" /var/lib/horizon /usr/sbin/nologin' |
  systemd-sysusers --replace=/usr/lib/sysusers.d/horizon.conf - >/dev/null 2>&1 || :

[ "$1" -ge 2 ] || exit 0

version=@VERSION@
schema=@SCHEMA_VERSION@
horizon=/usr/bin/horizon
settings=/etc/horizon/env
backups=/var/lib/horizon/backups

# say prints a line for whoever runs dnf and writes it to the journal as
# horizon-upgrade, since dnf5-automatic's report leaves scriptlet output
# out. $1 is the journal priority; an error goes to stderr.
say() {
  priority=$1
  shift
  if [ "$priority" = err ]; then
    printf 'horizon: %s\n' "$*" >&2
  else
    printf 'horizon: %s\n' "$*"
  fi
  printf '%s\n' "$*" | systemd-cat -t horizon-upgrade -p "$priority" >/dev/null 2>&1 || :
}

# A release whose snapshot command cannot skip has nothing to take one with.
if ! "$horizon" admin snapshot --help 2>/dev/null | grep -q -e '--if-behind'; then
  say notice "no snapshot taken before installing $version: the installed horizon has no admin snapshot --if-behind"
  exit 0
fi

# The settings file holds KEY=value lines for systemd's EnvironmentFile=.
# It is read here as text and never run, since a value may hold characters
# a shell would expand. The last HORIZON_DATABASE_URL wins, as it does for
# systemd, and one pair of quotes around the value is dropped.
url=
if [ -r "$settings" ]; then
  url=$(sed -n 's/^[[:space:]]*HORIZON_DATABASE_URL[[:space:]]*=[[:space:]]*//p' "$settings" | tail -n 1 | sed 's/[[:space:]]*$//')
fi
case $url in
  \"*\")
    url=${url#\"}
    url=${url%\"}
    ;;
  \'*\')
    url=${url#\'}
    url=${url%\'}
    ;;
esac
if [ -z "$url" ]; then
  say notice "no snapshot taken before installing $version: $settings sets no HORIZON_DATABASE_URL"
  exit 0
fi

installed=$("$horizon" version 2>/dev/null) || installed="the installed horizon"

# The service's StateDirectory=, which systemd creates as this does on the
# service's first start; the snapshots go in it.
[ -d /var/lib/horizon ] || install -d -o horizon -g horizon -m 0700 /var/lib/horizon
[ -d "$backups" ] || install -d -o horizon -g horizon -m 0700 "$backups"

# As horizon rather than root, so the files are the service's, with no
# environment but PATH and the URL. The URL goes in on stdin, from the
# shell's own printf, because a process's arguments and environment are
# readable by every user on the host, and it carries the database's
# password. The inner shell expands what is single-quoted.
# shellcheck disable=SC2016
if out=$(printf '%s\n' "$url" |
  setpriv --reuid=horizon --regid=horizon --init-groups -- env -i PATH=/usr/sbin:/usr/bin \
    sh -c 'IFS= read -r HORIZON_DATABASE_URL && export HORIZON_DATABASE_URL && exec "$0" admin snapshot --dir "$1" --if-behind "$2"' \
    "$horizon" "$backups" "$schema" 2>&1); then
  # The command prints one JSON object: the file it wrote as "path", or
  # why it wrote none as "skipped". One line of it is what is said.
  path=$(printf '%s\n' "$out" | sed -n 's/.*"path":"\([^"]*\)".*/\1/p')
  skipped=$(printf '%s\n' "$out" | sed -n 's/.*"skipped":"\([^"]*\)".*/\1/p')
  if [ -n "$path" ]; then
    say info "snapshot taken before installing $version: $path"
  elif [ -n "$skipped" ]; then
    say info "no snapshot taken before installing $version: $skipped"
  else
    say info "before installing $version, the snapshot said: $out"
  fi
  exit 0
fi
say err "the database snapshot before installing $version failed, so the transaction stops here and $installed is still installed. The next upgrade tries again. The snapshot said: $out"
exit 1

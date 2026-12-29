#!/bin/sh
set -eu
[ -f /config/sabnzbd.ini ] || printf '[misc]\nhost_whitelist = %s,\n' "$KADRAN_HOST" > /config/sabnzbd.ini
exec "$@"

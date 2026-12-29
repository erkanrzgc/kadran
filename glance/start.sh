#!/bin/sh
set -eu
[ -e /app/config/glance.yml ] || printf "pages:\n  - name: Home\n    columns:\n      - size: full\n        widgets:\n          - type: calendar\n          - type: hacker-news\n" > /app/config/glance.yml
exec "$@"

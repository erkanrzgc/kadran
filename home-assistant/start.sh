#!/bin/sh
set -eu
[ -e /config/configuration.yaml ] || python3 -m homeassistant --script ensure_config --config /config >/dev/null
grep -q '^http:' /config/configuration.yaml || printf '\nhttp:\n  use_x_forwarded_for: true\n  trusted_proxies:\n    - 172.16.0.0/12\n    - 10.0.0.0/8\n    - 192.168.0.0/16\n' >> /config/configuration.yaml
exec "$@"

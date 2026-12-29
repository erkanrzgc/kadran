#!/bin/sh
set -eu
cd /data
if [ ! -e homeserver.yaml ]; then
  python -m synapse.app.homeserver --server-name "$SYNAPSE_SERVER_NAME" --config-path homeserver.yaml --data-directory /data --generate-config --report-stats=no --open-private-ports
  ( until register_new_matrix_user -u admin -p "$ADMIN_PASSWORD" -a -c homeserver.yaml http://localhost:8008; do sleep 2; done ) &
fi
set -- python -m synapse.app.homeserver --config-path homeserver.yaml
exec "$@"

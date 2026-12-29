#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export AUTHENTIK_POSTGRESQL__HOST="${db_host}"
export AUTHENTIK_POSTGRESQL__NAME="${db_name}"
export AUTHENTIK_POSTGRESQL__PASSWORD="${db_password}"
export AUTHENTIK_POSTGRESQL__PORT="${db_port}"
export AUTHENTIK_POSTGRESQL__USER="${db_user}"
(AUTHENTIK_LISTEN__HTTP=0.0.0.0:9001 AUTHENTIK_LISTEN__HTTPS=0.0.0.0:9444 AUTHENTIK_LISTEN__METRICS=0.0.0.0:9301 exec ak worker) &
exec "$@"

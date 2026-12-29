#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export ESPOCRM_DATABASE_HOST="${db_host}"
export ESPOCRM_DATABASE_NAME="${db_name}"
export ESPOCRM_DATABASE_PASSWORD="${db_password}"
export ESPOCRM_DATABASE_PORT="${db_port}"
export ESPOCRM_DATABASE_USER="${db_user}"
exec "$@"

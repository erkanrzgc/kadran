#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export JOOMLA_DB_HOST="${db_host}:${db_port}"
export JOOMLA_DB_NAME="${db_name}"
export JOOMLA_DB_PASSWORD="${db_password}"
export JOOMLA_DB_USER="${db_user}"
exec "$@"

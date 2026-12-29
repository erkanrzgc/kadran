#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export REDMINE_DB_DATABASE="${db_name}"
export REDMINE_DB_PASSWORD="${db_password}"
export REDMINE_DB_POSTGRES="${db_host}"
export REDMINE_DB_USERNAME="${db_user}"
exec "$@"

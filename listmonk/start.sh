#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
export LISTMONK_db__database="${db_name}"
export LISTMONK_db__host="${db_host}"
export LISTMONK_db__password="${db_password}"
export LISTMONK_db__port="${db_port}"
export LISTMONK_db__user="${db_user}"
exec "$@"

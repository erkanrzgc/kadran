#!/bin/sh
set -eu
db_url=${DATABASE_URL:?this app needs a database}
rest=${db_url#*://}
db_user=${rest%%:*} rest=${rest#*:}
db_password=${rest%%@*} rest=${rest#*@}
db_host=${rest%%:*} rest=${rest#*:}
db_port=${rest%%/*} db_name=${rest#*/}
redis_url=${REDIS_URL:?this app needs Redis}
rest=${redis_url#*://}
redis_user=${rest%%:*} rest=${rest#*:}
redis_password=${rest%%@*} rest=${rest#*@}
redis_host=${rest%%:*} rest=${rest#*:}
redis_port=${rest%%/*} redis_name=${rest#*/}
export PAPERLESS_DBHOST="${db_host}"
export PAPERLESS_DBNAME="${db_name}"
export PAPERLESS_DBPASS="${db_password}"
export PAPERLESS_DBUSER="${db_user}"
export PAPERLESS_REDIS="${redis_url}"
exec "$@"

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
export AP_POSTGRES_DATABASE="${db_name}"
export AP_POSTGRES_HOST="${db_host}"
export AP_POSTGRES_PASSWORD="${db_password}"
export AP_POSTGRES_PORT="${db_port}"
export AP_POSTGRES_USERNAME="${db_user}"
export AP_REDIS_HOST="${redis_host}"
export AP_REDIS_PASSWORD="${redis_password}"
export AP_REDIS_PORT="${redis_port}"
exec "$@"

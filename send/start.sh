#!/bin/sh
set -eu
redis_url=${REDIS_URL:?this app needs Redis}
rest=${redis_url#*://}
redis_user=${rest%%:*} rest=${rest#*:}
redis_password=${rest%%@*} rest=${rest#*@}
redis_host=${rest%%:*} rest=${rest#*:}
redis_port=${rest%%/*} redis_name=${rest#*/}
export REDIS_HOST="${redis_host}"
export REDIS_PASSWORD="${redis_password}"
export REDIS_PORT="${redis_port}"
exec "$@"

#!/bin/sh
set -eu
php-fpm8.1 --daemonize
exec "$@"

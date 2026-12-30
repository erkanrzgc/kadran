#!/kadran/busybox sh
set -eu
umask 077
# Aynı tar okuyucusu hem yolları denetler hem dosyaları açar.
exec /kadran/job

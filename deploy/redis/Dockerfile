# Uygulama başına Redis imajı (K-172); sunucu Valkey'dir. kadrand bunu kendi
# sürümünün commit'inden, Postgres imajıyla (K-171) aynı yoldan derler; bağlam
# deponun köküdür.
#
# Resmi imaj root başlayıp kullanıcı değiştiriyor; Kadran'ın yeteneksiz
# konteynerinde kalkmıyor (ölçüldü). 999, o imajdaki valkey kullanıcısıdır ve
# SAYI olmalı: yürütücü diskin sahibini buradan okuyor.
FROM valkey/valkey:9-trixie@sha256:4f4df4329a2987d49cc51196136f523cbba2f8bd331cca23a7d85ca058e2d28d
COPY deploy/redis/entrypoint.sh /usr/local/lib/kadran/entrypoint.sh
USER 999
ENTRYPOINT ["bash", "/usr/local/lib/kadran/entrypoint.sh"]

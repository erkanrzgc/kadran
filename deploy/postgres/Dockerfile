# Uygulama başına Postgres imajı (K-171). kadrand bunu kendi sürümünün
# commit'inden, uygulama imajlarıyla aynı yoldan derler; bağlam deponun köküdür.
#
# Resmi imaj root başlayıp sahiplik değiştiriyor; Kadran'ın yeteneksiz
# konteynerinde kalkmıyor (ölçüldü). 999, o imajdaki postgres kullanıcısıdır ve
# SAYI olmalı: yürütücü diskin sahibini buradan okuyor.
FROM postgres:18-trixie@sha256:5bf055c7e002b432aea71501b03b09c53097f68e4456a87529efb48637fae579
COPY deploy/postgres/entrypoint.sh /usr/local/lib/kadran/entrypoint.sh
USER 999
ENTRYPOINT ["bash", "/usr/local/lib/kadran/entrypoint.sh"]

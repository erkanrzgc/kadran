# Uygulamanın kendi yerel imajından türeyen tek seferlik iş (K-201, K-203):
# dağıtım komutu ya da dosya okuma. Taban imajın ONBUILD adımları
# USER ve WORKDIR dahil işin ayarlarını değiştirebilir.
ARG BASE
FROM busybox@sha256:d08c8fa1bd2ff48a2e28bab531d5076edf66eed42730a526557206210ebe529c AS tools
FROM ${BASE}
COPY --from=tools /bin/busybox /kadran/busybox
COPY deploy/apprun/run.sh /kadran/run.sh
HEALTHCHECK NONE
ENTRYPOINT ["/kadran/busybox", "sh", "/kadran/run.sh"]

# Kadran CLI imajı (K-187): ghcr.io/erkanrzgc/kadran
#
# İçinde yalnız yayının kendi ikilisi, lisansları ve OpenSSH istemcisi var; sunucu parçaları
# yok. İkili burada DERLENMEZ: packages.yml yayından indirir ve SHA256SUMS ile doğrular.
FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

ARG TARGETARCH

# ssh, parola dosyasında karşılığı olmayan bir uid ile çalışmaz ("No user exists for uid").
# 1000: Linux masaüstünde ilk kullanıcının uid'si; bağlanan ~/.ssh'ın sahibi tutsun.
RUN apk add --no-cache openssh-client-default \
    && adduser -D -u 1000 kadran

COPY LICENSE THIRD_PARTY_LICENSES.txt /usr/share/licenses/kadran/
COPY --chmod=0755 kadran-linux-${TARGETARCH} /usr/local/bin/kadran

USER kadran
WORKDIR /home/kadran
ENTRYPOINT ["kadran"]

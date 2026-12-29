FROM ghcr.io/paperless-ngx/paperless-ngx@sha256:51992fd0d2b070a52c55b389025ee13d80991f05828f3c07b360e15d6a58b517
COPY paperless-ngx/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/init"]
CMD []

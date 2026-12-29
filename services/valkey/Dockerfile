FROM valkey/valkey@sha256:082126f460d612af52b7266ca1b20e870a2f03487c680fabd1d6c053f6d2d6b1
USER 999
ENTRYPOINT ["/bin/sh","-c","exec valkey-server --requirepass \"$VALKEY_PASSWORD\" --dir /data --appendonly yes"]
CMD []

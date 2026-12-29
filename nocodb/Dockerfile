FROM nocodb/nocodb@sha256:21ad9b7518dce838a8c858a642405b2341f1f795b0ac5f5f98e4c89fbdde9d11
COPY nocodb/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/bin/dumb-init","--"]
CMD ["/usr/src/appEntry/start.sh"]

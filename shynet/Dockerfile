FROM milesmcc/shynet@sha256:ba54f7797a6bd8bcdbe6906aeed3d55e5c62e9de00aedd1d2a6b3cd8e4c17379
COPY shynet/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["./entrypoint.sh"]

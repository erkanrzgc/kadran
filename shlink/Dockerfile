FROM shlinkio/shlink@sha256:541d6ac3d3465e82588b716a48b3aa0d43ae5fec7c8b01ec78e8b185bef651f1
COPY shlink/start.sh /kadran/start.sh
USER 1001
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/bin/sh","./docker-entrypoint.sh"]
CMD []

FROM ghcr.io/requarks/wiki@sha256:46ac4884805b0ebb2101659024890f9a280a9d65bc35767585f859698a5f01ad
COPY wikijs/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["node","--no-deprecation","server"]

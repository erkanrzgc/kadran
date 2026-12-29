FROM ghostfolio/ghostfolio@sha256:701d6a72eae71960f340da9af250f792eee19dcd8b0397e6977ca899de5e29e3
COPY ghostfolio/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["/ghostfolio/entrypoint.sh"]

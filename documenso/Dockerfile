FROM documenso/documenso@sha256:0a3221a7075fd88f029bfb132c1bf863f70cc8b2c2302535b983b6b47eca52c2
COPY documenso/start.sh /kadran/start.sh
USER 1001
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["sh","start.sh"]

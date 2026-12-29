FROM neo4j@sha256:cc4a557fe6ca37e102b27f2955cacc761d5eb7429d1c7d44da85f3cf28f80fea
COPY neo4j/start.sh /kadran/start.sh
USER 7474
ENTRYPOINT ["/bin/sh","/kadran/start.sh","tini","-g","--","/startup/docker-entrypoint.sh"]
CMD ["neo4j"]

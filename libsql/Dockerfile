FROM ghcr.io/tursodatabase/libsql-server@sha256:df2fc3d8753aa096b0df0d1f2a16d6009442992f62b2bc6292d96b8a3f5f6de9
USER 666
ENTRYPOINT ["/bin/sqld"]
CMD ["--db-path","/var/lib/sqld/data.sqld","--http-listen-addr","0.0.0.0:8080"]

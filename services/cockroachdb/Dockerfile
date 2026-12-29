FROM cockroachdb/cockroach@sha256:8c9855c1309f65b588ba12c7cc20323f3f34d53a7048763da4d27efc20ffb32d
USER 1000
ENTRYPOINT ["/cockroach/cockroach"]
CMD ["start-single-node","--insecure","--store=/cockroach/cockroach-data","--cache=128MiB","--max-sql-memory=256MiB"]

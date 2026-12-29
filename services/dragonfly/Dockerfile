FROM docker.dragonflydb.io/dragonflydb/dragonfly@sha256:5fb33b152ccf54d304e1914cb6b94e0a18f06a70140762f50ed51a63de49c858
USER 999
ENTRYPOINT ["dragonfly"]
CMD ["--dir=/data","--dbfilename=dump","--maxmemory=384mb","--proactor_threads=1","--force_epoll","--snapshot_cron=*/5 * * * *"]

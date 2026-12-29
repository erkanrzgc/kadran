FROM postgrest/postgrest@sha256:69ce4e101755c94fd8381ba9a1fc69793a1853fb53dc3482a0771da98205dcaa
USER 0
COPY --from=busybox@sha256:d08c8fa1bd2ff48a2e28bab531d5076edf66eed42730a526557206210ebe529c /bin/busybox /bin/sh
COPY postgrest/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh"]
CMD ["/bin/postgrest"]

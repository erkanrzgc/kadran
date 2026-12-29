FROM chocobozzz/peertube@sha256:e679f996b82bc1c42524c5ac9c8b5fba82bd19b26f8cac9c32c1b3b0d2b0bdf0
COPY peertube/start.sh /kadran/start.sh
USER 999
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/local/bin/entrypoint.sh"]
CMD ["node","dist/server"]

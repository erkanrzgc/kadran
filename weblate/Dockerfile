FROM weblate/weblate@sha256:16900ec3e38ca194e097cb68af140a04a40b803b85f81f83db29a6e641d2bf39
COPY weblate/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/app/bin/start"]
CMD ["runserver"]

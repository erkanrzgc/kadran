FROM registry.gitlab.com/timvisee/send@sha256:bf4e8a328e8ffdc21122b7ee47f6934a0c208f69f46bbef8adea862e937e64ae
COPY send/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["node","server/bin/prod.js"]

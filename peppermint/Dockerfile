FROM pepperlabs/peppermint@sha256:d13932713561c8d69baea49820ba2d42ea145b28193b6a7e33950a05812406fd
COPY peppermint/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["pm2-runtime","ecosystem.config.js"]

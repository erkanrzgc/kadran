FROM etherpad/etherpad@sha256:ab32a8f31cf49391625c3c16889db3da0c4f05080d5e956a5ce2fa43482699ef
COPY etherpad/start.sh /kadran/start.sh
USER 5001
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["sh","-c","cd src && exec node --require tsx/cjs node/server.ts"]

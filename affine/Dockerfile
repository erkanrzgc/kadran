FROM ghcr.io/toeverything/affine@sha256:972600b96043648d6ddc5587298d18ad020507c969c779475877157567d0c687
USER 0
RUN chmod 0755 /root && mkdir -p /root/.affine/storage /root/.affine/config && chown -R 1000:1000 /root
COPY affine/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["sh","-c","node ./scripts/self-host-predeploy.js && exec node ./dist/main.js"]

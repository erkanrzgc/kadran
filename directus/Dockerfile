FROM directus/directus@sha256:6bb943bdbcbce928bde9e58c7c66c93e939f2178b4731eba3e6ca2d1aeae5365
COPY directus/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["node","docker-entrypoint.cjs"]

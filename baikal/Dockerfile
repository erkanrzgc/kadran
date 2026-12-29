FROM ckulka/baikal@sha256:1a901125d121a3e414cda87c617bd322c57ae86b9d2aedbff7b3a7ac84bb23aa
USER 0
RUN mkdir -p /var/cache/nginx /run/php && rm /docker-entrypoint.d/40-php-fpm.sh && chown -R 101:101 /var/cache/nginx /run /var/log /var/www/baikal
COPY baikal/start.sh /kadran/start.sh
USER 101
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/docker-entrypoint.sh"]
CMD ["nginx","-g","daemon off;"]

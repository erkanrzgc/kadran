FROM espocrm/espocrm@sha256:d2cd685f3e88578d302be67af95bcd3fa2a55f4f3e2e05fb44be7544e49843fd
USER 0
RUN mkdir -p /var/www/html && chown -R 33:33 /var/www/html
COPY espocrm/start.sh /kadran/start.sh
USER 33
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["apache2-foreground"]

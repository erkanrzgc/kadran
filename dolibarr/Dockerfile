FROM dolibarr/dolibarr@sha256:e99d28ab21eac13e46ee708c351a061e651bda1c432d59f133816954281b8cd7
USER 0
RUN mkdir -p /usr/local/etc/php /var/www/html/conf /var/www/documents /run/apache2 /var/log/apache2 && chown -R 33:33 /usr/local/etc/php /var/www/html/conf /var/www/documents /run/apache2 /var/log/apache2
COPY dolibarr/start.sh /kadran/start.sh
USER 33
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-run.sh"]
CMD ["apache2-foreground"]

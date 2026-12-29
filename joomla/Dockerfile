FROM joomla@sha256:c02ed43cf567752a7d61d1f1f4e449a0065d0ff776e05afbedefb0e86b2c0620
COPY joomla/start.sh /kadran/start.sh
USER 33
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/entrypoint.sh"]
CMD ["apache2-foreground"]

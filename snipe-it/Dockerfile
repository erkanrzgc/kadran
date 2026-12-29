FROM snipe/snipe-it@sha256:7461f822025d66a5d5463abe365a0159207991bf5e2df7e4b245688acf4da08d
USER 0
RUN sed -i "s#^logfile=.*#logfile=/dev/null#;s#^user=.*##" /supervisord.conf; mkdir -p /var/lib/snipeit && chown -R 33:33 /var/www/html /var/lib/snipeit /var/run /run /var/log /etc/apache2
USER 33

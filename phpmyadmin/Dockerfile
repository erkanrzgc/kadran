FROM phpmyadmin@sha256:f56eda31dc741a8e2e785ca74afc825e368f1f6dc4ee2f85e70e69c47de5f0c1
USER 0
RUN mkdir -p /etc/phpmyadmin /sessions /run/apache2 /var/log/apache2 && chown -R 33:33 /etc/phpmyadmin /sessions /run/apache2 /var/log/apache2
USER 33

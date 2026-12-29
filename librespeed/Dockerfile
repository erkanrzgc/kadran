FROM ghcr.io/librespeed/speedtest@sha256:2e1e2f83b427c4bd020cc3a2308239a9e87cce93e530d939a5b1238e1fbb91e9
USER 0
RUN chown -R 33:33 /etc/apache2 /var/www/html /var/run/apache2 /var/log/apache2
USER 33

FROM stalwartlabs/stalwart@sha256:268bd7156574885e3ef61bda9875a3cf264210461a006930543af978854c1353
USER 0
RUN cat /usr/local/bin/stalwart > /usr/local/bin/s && chmod 755 /usr/local/bin/s && mv /usr/local/bin/s /usr/local/bin/stalwart
RUN mkdir -p /opt/stalwart /etc/stalwart /var/lib/stalwart && chown -R 1000:1000 /opt/stalwart /etc/stalwart /var/lib/stalwart
USER 1000

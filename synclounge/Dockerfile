FROM lscr.io/linuxserver/synclounge@sha256:bde0b96a6788076b7cd22cf9f7912efdb84ff5f96e5ab2f7d792a38f4aa68ab1
USER 0
RUN groupmod -o -g 1000 abc && usermod -o -u 1000 abc && for d in /run /app /config /var/lib/nginx /var/log/nginx; do [ ! -e $d ] || chown -R abc:abc $d; done && rm -f /command/s6-setuidgid && printf '#!/bin/sh\nshift\nexec "$@"\n' > /command/s6-setuidgid && chmod 755 /command/s6-setuidgid
USER 1000

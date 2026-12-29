FROM lscr.io/linuxserver/cops@sha256:ab199e2e66d3e71a61b4489665621b7cbd05c0cebf9c482905cb8922d85c80fa
USER 0
RUN groupmod -o -g 1000 abc && usermod -o -u 1000 abc && for d in /run /app /config /var/lib/nginx /var/log/nginx; do [ ! -e $d ] || chown -R abc:abc $d; done && rm -f /command/s6-setuidgid && printf '#!/bin/sh\nshift\nexec "$@"\n' > /command/s6-setuidgid && chmod 755 /command/s6-setuidgid
USER 1000

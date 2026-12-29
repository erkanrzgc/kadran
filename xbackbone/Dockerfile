FROM lscr.io/linuxserver/xbackbone@sha256:24ef167171a2e9f9929bbadf6ff38ad6e60c8e30859230bd9770cd2151e68c61
USER 0
RUN groupmod -o -g 1000 abc && usermod -o -u 1000 abc && for d in /run /app /config /var/lib/nginx /var/log/nginx; do [ ! -e $d ] || chown -R abc:abc $d; done && rm -f /command/s6-setuidgid && printf '#!/bin/sh\nshift\nexec "$@"\n' > /command/s6-setuidgid && chmod 755 /command/s6-setuidgid
USER 1000

FROM lscr.io/linuxserver/projectsend@sha256:52133586c5f7624fa3519514e6b3db33afd7daab1a9fccbbd73585fe5f0a00c4
USER 0
RUN groupmod -o -g 1000 abc && usermod -o -u 1000 abc && mkdir -p -m 1777 /tmp/.X11-unix && for d in /run /app /config /defaults /etc/xdg /usr/share/selkies/web /var/lib/nginx /var/log/nginx; do [ ! -e $d ] || chown -R abc:abc $d; done && rm -f /command/s6-setuidgid && printf '#!/bin/sh\nshift\nexec "$@"\n' > /command/s6-setuidgid && printf '#!/bin/sh\nexit 0\n' > /usr/bin/lsiown && chmod 755 /command/s6-setuidgid /usr/bin/lsiown && chmod -R a+rx /etc/s6-overlay && for f in /docker-mods /migrations; do [ ! -e $f ] || chmod -R a+rx $f; done
USER 1000

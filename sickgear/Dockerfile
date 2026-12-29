FROM lscr.io/linuxserver/sickgear@sha256:17f331d1bc68ce2d86d46554cd830949aeb8bf1db49c58febddb918ad925625e
USER 0
RUN groupmod -o -g 1000 abc && usermod -o -u 1000 abc && mkdir -p -m 1777 /tmp/.X11-unix && for d in /run /app /config /defaults /etc/xdg /usr/share/selkies/web /var/lib/nginx /var/log/nginx; do [ ! -e $d ] || chown -R abc:abc $d; done && rm -f /command/s6-setuidgid && printf '#!/bin/sh\nshift\nexec "$@"\n' > /command/s6-setuidgid && printf '#!/bin/sh\nexit 0\n' > /usr/bin/lsiown && chmod 755 /command/s6-setuidgid /usr/bin/lsiown && chmod -R a+rx /etc/s6-overlay && for f in /docker-mods /migrations; do [ ! -e $f ] || chmod -R a+rx $f; done
USER 1000

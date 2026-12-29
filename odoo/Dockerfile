FROM odoo@sha256:ecba90513ed3f4e79e062abd52ce049391a958c2a243084ef12aec2a1d2876e2
COPY odoo/start.sh /kadran/start.sh
USER 100
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/entrypoint.sh"]
CMD ["odoo"]

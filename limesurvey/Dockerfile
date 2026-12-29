FROM martialblog/limesurvey@sha256:dbbdb2175a00833c087527907a81da4e2839f68800060458f854878e0139adad
COPY limesurvey/start.sh /kadran/start.sh
USER 33
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/usr/local/bin/entrypoint.sh"]
CMD ["apache2-foreground"]

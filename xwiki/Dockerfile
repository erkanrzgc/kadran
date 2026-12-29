FROM xwiki@sha256:775683ef68ea5766396436503a60950b472b832680321096995708c4d1f8a0f5
USER 0
RUN cd /usr/local/tomcat && chown -R 1000:1000 conf logs temp work && chown 1000:1000 webapps/ROOT/WEB-INF webapps/ROOT/WEB-INF/*.*
COPY xwiki/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["xwiki"]

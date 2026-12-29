FROM sonarqube@sha256:823d10b1fb7b1524c9abd339f13caefbe52a5d1e26f5b3d436099b0aa7e941dc
COPY sonarqube/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","/opt/sonarqube/docker/entrypoint.sh"]
CMD []

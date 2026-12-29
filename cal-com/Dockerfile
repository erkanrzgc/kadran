FROM calcom/cal.com@sha256:ace3bb1219fb7306585ab9f4d94d41af7ee064c343db0498173436bbe857bd49
USER 0
RUN mkdir -p /calcom/.yarn /calcom/.turbo /calcom/apps/web/.next /calcom/apps/web/public /calcom/apps/web/.turbo && chown -R 1000:1000 /calcom/.yarn /calcom/.turbo /calcom/apps/web/.next /calcom/apps/web/public /calcom/apps/web/.turbo && chown 1000:1000 /calcom /calcom/apps/web
COPY cal-com/start.sh /kadran/start.sh
USER 1000
ENTRYPOINT ["/bin/sh","/kadran/start.sh","docker-entrypoint.sh"]
CMD ["/calcom/scripts/start.sh"]

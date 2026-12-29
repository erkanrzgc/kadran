FROM chatwoot/chatwoot@sha256:dd401384192b651d8d48555eacf521ea25291d30526fff9466dfab219c9888bd
USER 0
RUN mkdir -p /app/tmp /app/log /app/storage && chown -R 1000:1000 /app/tmp /app/log /app/storage
USER 1000
CMD ["sh","-c","bundle exec rails db:chatwoot_prepare && (bundle exec sidekiq -C config/sidekiq.yml &) && exec bundle exec rails s -p 3000 -b 0.0.0.0"]

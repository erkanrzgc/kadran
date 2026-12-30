package autobuild

// staticPlan, deposu olduğu gibi yayınlanan site. public/ varsa yalnız o sunulur.
func staticPlan(f Files) (Plan, error) {
	from := "."
	switch {
	case f.has("public/index.html"):
		from = "public"
	case !f.has("index.html"):
		return Plan{}, missing(KindStatic)
	}
	return Plan{Kind: KindStatic, Dockerfile: siteStage(from, false)}, nil
}

// siteStage, düz dosyaları Caddy ile sunan son aşama.
//
//   - Noktayla başlayan dosyalar (.env, .git, .kadran) silinir, .well-known kalır.
//   - Caddy kopyalanarak çalışır: imajdakinin dosya yetkisi var ve
//     no-new-privileges altında açılmaz.
//   - Tek sayfa sitede bilinmeyen adres index.html'e gider; 404.html varsa ya da
//     site düzse 404 döner.
func siteStage(from string, spa bool) string {
	fallback := "false"
	if spa {
		fallback = "[ ! -f /site/404.html ]"
	}
	return "FROM " + registry + `caddy:2-alpine
COPY ` + from + ` /site
RUN find /site -mindepth 1 -name '.*' ! -name '.well-known' -prune -exec rm -rf {} + && chmod -R a+rX /site && cp /usr/bin/caddy /usr/local/bin/site && \
if ` + fallback + `; then last=/index.html; else last=; fi && \
printf '%s\n' '{' 'admin off' 'persist_config off' '}' ':{$PORT:8080} {' 'root * /site' 'encode zstd gzip' "try_files {path} {path}/index.html {path}.html $last" 'file_server' 'handle_errors {' 'rewrite * /404.html' 'file_server' '}' '}' > /etc/site.caddy
ENV XDG_DATA_HOME=/tmp XDG_CONFIG_HOME=/tmp
USER ` + runAs + `
CMD ["site","run","--config","/etc/site.caddy","--adapter","caddyfile"]
`
}

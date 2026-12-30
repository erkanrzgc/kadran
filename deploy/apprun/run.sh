#!/kadran/busybox sh
# Tek seferlik iş (internal/apprun). Sonuç, stdout'ta işe özel rastgele değerle
# başlayan satırdır: "<değer> <çıkış kodu> [<ek>]". Kadran yalnız ona inanır.
b=/kadran/busybox

# Komut betikle aynı kullanıcıyla koşuyor ve /proc/1/environ'ı okuyabilir.
# Değer orada kalmasın diye boruyla taşınır ve betik onsuz yeniden başlar.
if [ -n "${KADRAN_TOKEN:-}" ]; then
	exec 3<<-TOKEN
	$KADRAN_TOKEN
	TOKEN
	exec $b env -u KADRAN_TOKEN $b sh /kadran/run.sh
fi
read -r token <&3
exec 3<&-

finish() {
	printf '\n%s %s\n' "$token" "$*"
	exit 0
}

run() {
	command=$KADRAN_COMMAND
	unset KADRAN_COMMAND KADRAN_MODE
	if [ -x /bin/sh ]; then
		/bin/sh -c "$command"
	else
		$b sh -c "$command"
	fi
	finish $?
}

# Çıkış kodları internal/apprun/files.go'daki fileErrors ile aynıdır.
# realpath yalnız denetim anındaki hedefi gösterir. Uygulama diske yazarken
# bağlantıyı değiştirebilir; okuma iş konteynerinin izinleriyle sınırlıdır.
find_path() {
	[ -e "$KADRAN_PATH" ] || finish 3
	real=$($b realpath "$KADRAN_PATH") || finish 3
	case "$real/" in
	/proc/* | /sys/* | /dev/*) finish 4 ;;
	esac
}

# Önce "<kip> <boyut> <zaman>" satırları, boş satır, sonra NUL ile ayrılmış adlar.
list() {
	find_path
	[ -d "$KADRAN_PATH" ] || finish 5
	[ -r "$KADRAN_PATH" ] && [ -x "$KADRAN_PATH" ] || finish 6
	dir=${KADRAN_PATH%/}
	set --
	hidden=0
	for f in "$dir"/.* "$dir"/*; do
		case "$f" in "$dir/." | "$dir/..") continue ;; esac
		[ -e "$f" ] || [ -L "$f" ] || continue
		if [ $# -lt "$KADRAN_LIMIT" ]; then set -- "$@" "$f"; else hidden=$((hidden + 1)); fi
	done
	if [ $# -gt 0 ]; then
		$b stat -c '%f %s %Y' "$@" || finish 8
		echo
		for f in "$@"; do printf '%s\0' "${f##*/}"; done | $b base64 -w 3000
	fi
	finish 0 $hidden
}

# Özet, gönderilen baytların özetidir: dosya okunurken değişse de ikisi tutar.
read_file() {
	find_path
	[ -d "$KADRAN_PATH" ] && finish 7
	[ -f "$KADRAN_PATH" ] || finish 4
	[ -r "$KADRAN_PATH" ] || finish 6
	[ "$($b stat -L -c %s "$KADRAN_PATH")" -le "$KADRAN_LIMIT" ] || finish 9
	exec 5>&1
	sum=$({ { $b head -c $((KADRAN_LIMIT + 1)) "$KADRAN_PATH" | $b tee /dev/fd/3 | $b sha256sum >&4; } 3>&1 | $b base64 -w 3000 >&5; } 4>&1)
	finish 0 "${sum%% *}"
}

case "$KADRAN_MODE" in
run) run ;;
list) list ;;
read) read_file ;;
*) finish 2 ;;
esac

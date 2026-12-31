package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// appDeleteTimeout: sunucu her konteynere kapanması için 10 saniye tanır;
// kopyalı bir uygulamada bunlar ardışıktır (sidecar'ın lifecycleTimeout'u kadar).
const appDeleteTimeout = 4 * time.Minute

// appUninstallTimeout: -services kaldırmadan önce iki servisi de yedekler.
const appUninstallTimeout = 30 * time.Minute

// runAppDelete, uygulamayı ve izlerini kaldırır.
//
// ── Onay istemiyor, ve bu kasıtlı ───────────────────────────────────
//
// Bir CLI çağrısı zaten açık bir niyettir; üstüne "emin misiniz?"
// sormak, operatörü refleksle `y` yazmaya alıştırmaktan başka bir şey
// yapmaz. Gerçek koruma sunucuda: canlı sürümü olan bir uygulama
// REDDEDİLİYOR. -live ile silinebilir, ama yalnız TOTP açıksa ve her
// seferinde yeni bir kodla (K-181): çalınmış bir oturum yayındaki siteyi
// bu komutla düşüremez.
//
// ⚠ Hata ön eki yok (K-068): sunucunun hataları kendi kendini
// açıklıyor ("uygulamanın canlı sürümü var (r1) — ...") ve sonuç iddia
// eden bir ön ek, kullanıcıyı ilk üç kelimeden yanlış sonuca götürür.
func (c *cli) runAppDelete(ctx context.Context, args []string) int {
	fs, o := c.appDeleteFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran app delete <app> [target] — " +
			"options go BEFORE the app name")
	}

	if *o.skipBackup && !*o.services {
		return c.usageError("-skip-backup is only for -services: the app alone needs no final backup")
	}
	timeout := appDeleteTimeout
	if *o.services {
		timeout = appUninstallTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, _, err := c.connect(ctx, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: fs.Arg(0), Live: *o.live, Services: *o.services, SkipBackup: *o.skipBackup})
	if err != nil {
		return c.fail(fmt.Errorf("app delete: %w", err))
	}

	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}
	// NE yok edildiği yazdırılıyor: "silindi" tek başına hiçbir şey
	// söylemiyor, çünkü boş bir kayıt da beş sürümlü bir uygulama da
	// aynı cevabı verirdi.
	fmt.Fprintf(c.stdout, "%s deleted · %d containers · %d releases · %d deployment records\n",
		resp.GetAppId(), resp.GetContainersRemoved(),
		resp.GetReleasesDeleted(), resp.GetDeploymentsDeleted())

	// ⚠ NE SİLİNMEDİĞİ de söylenmeli.
	//
	// `app delete` hacim verisine dokunmuyor — geri alınamaz bir veri
	// kaybının tek bir komutun yan etkisi olması bu projede kabul
	// edilmiyor. Ama sessiz kalmak da kabul edilemez: kullanıcı
	// uygulamayı sildiğinde diskin de gittiğini varsayar ve aylarca
	// farkına varmadan yer tüketir.
	//
	// Mesaj yolu ADLANDIRMIYOR: hacim kökü executor'ın yapılandırması ve
	// kadrand onu bilmiyor. Bilmediği bir yolu yazmak, doğrulanmamış bir
	// iddia olurdu.
	if kept := resp.GetVolumesKept(); len(kept) > 0 {
		fmt.Fprintf(c.stdout,
			"\n⚠ the DATA of %d volumes IS STILL ON DISK (not deleted): %s\n"+
				"  Delete it for good with: kadran leftovers remove %s root@server\n",
			len(kept), strings.Join(kept, ", "), resp.GetAppId())
	}
	return ExitOK
}

// appDeleteOpts, `app delete` komutunun bayrak değerleri.
type appDeleteOpts struct {
	asJSON *bool
	live   *bool

	services, skipBackup *bool
}

// appDeleteFlags, `app delete` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) appDeleteFlags() (*flag.FlagSet, *appDeleteOpts) {
	fs := c.newFlagSet("app delete")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	live := fs.Bool("live", false, "delete the app even while it is live: its site goes offline, and a fresh sign-in code is needed")
	return fs, &appDeleteOpts{asJSON: asJSON, live: live,
		services:   fs.Bool("services", false, "remove its database and Redis server too, after a final backup of each"),
		skipBackup: fs.Bool("skip-backup", false, "with -services: do not take the final backups"),
	}
}

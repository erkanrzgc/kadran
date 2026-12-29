package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"time"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Açılış ve gerekirse geri dönüş süresi ayrıca eklenir.
const rollbackTimeout = 3 * time.Minute

// runRollback, trafiği bir önceki sürüme geri çevirir.
//
// Hiçbir şey derlenmez: hedef sürümün imajı zaten var ve konteynerleri
// çoğu zaman durmuş hâlde bekliyor, yani işlem saniyeler sürer.
func (c *cli) runRollback(ctx context.Context, args []string) int {
	fs, o := c.rollbackFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran rollback <app> [target] — " +
			"options go BEFORE the app name")
	}

	explicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "timeout" {
			explicit = true
		}
	})
	setup, cancel := context.WithTimeout(ctx, *o.timeout)
	defer cancel()

	conn, _, err := c.connect(setup, fs.Arg(1))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	info, err := conn.RPC().GetApp(setup, &kadranv1.GetAppRequest{AppId: fs.Arg(0), ReleaseLimit: 1})
	if err != nil {
		return c.fail(fmt.Errorf("rollback: %w", err))
	}
	spec := info.GetApp().GetSpec()
	if explicit {
		ctx = setup
	} else {
		run, stop := context.WithTimeout(ctx, rollbackTimeout+client.StartBudget(spec, false))
		defer stop()
		ctx = run
	}
	resp, err := conn.RPC().Rollback(ctx, &kadranv1.RollbackRequest{AppId: fs.Arg(0)})
	if err != nil {
		// ⚠ "geri alınamadı" ÖN EKİ YOK ve bu K-068'in dersi. Sunucunun
		// hataları kendi kendini açıklıyor ("geri alınacak önceki sürüm
		// yok", "sağlık kapısında durdu, TRAFİK TAŞINMADI") ve bir ön ek
		// sonuç iddia ederse kullanıcı ilk üç kelimeyi okuyup yanlış
		// sonuca varır. Ön ek yalnızca hangi komutun konuştuğunu söylüyor.
		return c.fail(fmt.Errorf("rollback: %w", err))
	}

	if *o.asJSON {
		body, err := protoToJSON(resp)
		if err != nil {
			return c.fail(err)
		}
		return c.writeJSON(json.RawMessage(body))
	}

	fmt.Fprintf(c.stdout, "Rolled back: %s\n", resp.GetAppId())
	fmt.Fprintf(c.stdout, "  %s → %s\n", resp.GetFromReleaseId(), resp.GetToReleaseId())

	// Konteynerlerin yeniden kurulup kurulmadığı SUSULMUYOR: operatörün
	// "neden saniyeler değil de yarım dakika sürdü" sorusunu günlüğe
	// bakmadan yanıtlaması gerekiyor.
	if len(spec.GetParts().GetItems()) > 0 {
		fmt.Fprintln(c.stdout, "  Side services were left unchanged.")
	}
	if resp.GetRecreated() {
		fmt.Fprintf(c.stdout,
			"  Missing containers were recreated from the image.\n")
	}
	return ExitOK
}

// rollbackOpts, `rollback` komutunun bayrak değerleri.
type rollbackOpts struct {
	asJSON  *bool
	timeout *time.Duration
}

// rollbackFlags, `rollback` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) rollbackFlags() (*flag.FlagSet, *rollbackOpts) {
	fs := c.newFlagSet("rollback")
	asJSON := fs.Bool("json", false, "machine-readable JSON output")
	timeout := fs.Duration("timeout", rollbackTimeout, "overall time limit")
	return fs, &rollbackOpts{asJSON: asJSON, timeout: timeout}
}

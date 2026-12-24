//go:build dockere2e

package dockerdrv

import (
	"strings"
	"testing"
	"time"
)

// TestDatabaseAliasOnRealDocker, "db" adının gerçek Docker'da yalnız
// uygulamanın KENDİ ağında çözüldüğünü doğrular (K-171). Birim testi yalnız
// gönderilen gövdeyi görüyor; ada bağlanılabildiğini göremez.
func TestDatabaseAliasOnRealDocker(t *testing.T) {
	const (
		stranger = "e2eother"
		answer   = "veritabani-yanit-verdi"
		missing  = "db-bulunamadi"
		server   = `CMD ["sh", "-c", "mkdir /w; echo ` + answer + ` > /w/index.html; exec httpd -f -p 8080 -h /w"]`
		client   = `CMD ["sh", "-c", "for i in 1 2 3 4 5 6 7 8 9 10; do ` +
			`wget -T 2 -qO- http://db:8080/ && exit; sleep 0.5; done; echo ` + missing + `"]`
		serverSHA = "1111111111111111111111111111111111111111"
		clientSHA = "2222222222222222222222222222222222222222"
	)
	c := e2eClient(t)
	ctx := t.Context()

	clean := func() {
		for _, sel := range []Selector{
			{AppID: e2eApp, ReleaseID: databaseReleaseID},
			{AppID: e2eApp, ReleaseID: "r1"},
			{AppID: stranger, ReleaseID: "r1"},
		} {
			_, _ = c.ContainerRemove(t.Context(), sel)
		}
	}
	clean()

	run := func(app, release, sha string) {
		t.Helper()
		if _, err := c.NetworkEnsure(ctx, app); err != nil {
			t.Fatalf("NetworkEnsure(%s): %v", app, err)
		}
		if err := c.ContainerCreate(ctx, CreateSpec{
			AppID: app, ReleaseID: release, CommitSHA: sha,
			MemoryBytes: 64 << 20, CPUMillis: 250, BlkioWeight: 500,
		}); err != nil {
			t.Fatalf("ContainerCreate(%s/%s): %v", app, release, err)
		}
		if _, err := c.ContainerStart(ctx, Selector{AppID: app, ReleaseID: release}); err != nil {
			t.Fatalf("ContainerStart(%s/%s): %v", app, release, err)
		}
	}
	// follow: istemci bitince akış da biter, ayrıca beklemek gerekmez.
	output := func(app string) string {
		t.Helper()
		var out strings.Builder
		if err := c.ContainerLogs(ctx, Selector{AppID: app, ReleaseID: "r1"}, 0, true, time.Time{},
			func(data []byte, isStderr bool) error {
				if !isStderr {
					out.Write(data)
				}
				return nil
			}); err != nil {
			t.Fatalf("ContainerLogs(%s): %v", app, err)
		}
		return out.String()
	}

	buildTaggedImage(t, c, e2eApp, serverSHA, server)
	buildTaggedImage(t, c, e2eApp, clientSHA, client)
	buildTaggedImage(t, c, stranger, clientSHA, client)
	defer clean()

	run(e2eApp, databaseReleaseID, serverSHA)
	run(e2eApp, "r1", clientSHA)
	run(stranger, "r1", clientSHA)

	if got := output(e2eApp); !strings.Contains(got, answer) {
		t.Errorf("uygulama kendi veritabanına db adıyla ulaşamadı: %q", got)
	}
	if got := output(stranger); !strings.Contains(got, missing) || strings.Contains(got, answer) {
		t.Errorf("başka uygulamanın ağından db sonucu %q, %q bekleniyordu", got, missing)
	}
}

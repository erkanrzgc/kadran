package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

// fakeRemover, ne istendiğini tek satırda tutar.
type fakeRemover struct {
	called  *bool
	asked   string
	found   []bootstrap.Leftover
	removed []string
	ports   []string
	err     error
}

func (f *fakeRemover) ask(what string, o bootstrap.KeyOptions) {
	if f.called != nil {
		*f.called = true
	}
	f.asked = what + " " + o.Host
	if o.Sudo {
		f.asked += " sudo"
	}
}

func (f *fakeRemover) ListLeftovers(_ context.Context, o bootstrap.KeyOptions) ([]bootstrap.Leftover, error) {
	f.ask("list", o)
	return f.found, f.err
}

func (f *fakeRemover) RemoveLeftovers(_ context.Context, o bootstrap.KeyOptions, app string) ([]string, error) {
	f.ask("remove["+app+"]", o)
	return f.removed, f.err
}

func (f *fakeRemover) Uninstall(_ context.Context, o bootstrap.KeyOptions, deleteData bool) ([]string, error) {
	f.ask(map[bool]string{true: "delete", false: "keep"}[deleteData], o)
	return f.ports, f.err
}

func TestRemovalCommands(t *testing.T) {
	const root = " root@srv.example"
	blog := []bootstrap.Leftover{{App: "blog", Images: 2, Bytes: 5 << 20, Archives: 1}}
	failed := errors.New("still on the server: kadran/blog:aa")
	for _, tc := range []struct {
		line  string
		fake  fakeRemover
		code  int
		asked string
		says  string
	}{
		{"leftovers list" + root, fakeRemover{found: blog}, ExitOK, "list" + root, "blog"},
		{"leftovers list" + root, fakeRemover{}, ExitOK, "list" + root, "left nothing"},
		{"leftovers list -sudo ops@srv.example", fakeRemover{}, ExitOK, "list ops@srv.example sudo", "left nothing"},
		{"leftovers remove blog" + root, fakeRemover{removed: []string{"blog"}}, ExitOK, "remove[blog]" + root, "images of: blog"},
		{"leftovers remove -all" + root, fakeRemover{removed: []string{"a", "b"}}, ExitOK, "remove[]" + root, "images of: a, b"},
		{"leftovers remove -all" + root, fakeRemover{removed: []string{"a"}, err: failed}, ExitError, "remove[]" + root, "still on the server"},
		{"uninstall -delete-data" + root, fakeRemover{}, ExitOK, "delete" + root, "fail2ban with its SSH rule"},
		{"uninstall -keep-data" + root, fakeRemover{}, ExitOK, "keep" + root, "starts your apps again"},
		{"uninstall -delete-data" + root, fakeRemover{err: failed}, ExitError, "delete" + root, "still on the server"},
		{"uninstall -keep-data" + root, fakeRemover{ports: []string{"tcp 5432", "udp 53"}}, ExitOK, "keep" + root, "OPEN AGAIN: Kadran was blocking these ports, close them in your own firewall if you need to: tcp 5432, udp 53"},
		{"uninstall -keep-data" + root, fakeRemover{ports: []string{"tcp 5432"}, err: failed}, ExitError, "keep" + root, "need to: tcp 5432"},
		// Sunucuya hiç gitmeyenler.
		{"leftovers", fakeRemover{}, ExitUsage, "", "list or remove"},
		{"leftovers drop" + root, fakeRemover{}, ExitUsage, "", "list or remove"},
		{"leftovers remove" + root, fakeRemover{}, ExitUsage, "", "<app>|-all"},
		{"leftovers remove -all blog" + root, fakeRemover{}, ExitUsage, "", "<app>|-all"},
		{"leftovers remove ../blog" + root, fakeRemover{}, ExitUsage, "", "not an app name"},
		{"leftovers list unix:///run/kadran/api.sock", fakeRemover{}, ExitError, "", "root@server"},
		{"uninstall" + root, fakeRemover{}, ExitUsage, "", "choose one"},
		{"uninstall -keep-data -delete-data" + root, fakeRemover{}, ExitUsage, "", "choose one"},
		{"uninstall -delete-data", fakeRemover{}, ExitUsage, "", "-keep-data|-delete-data"},
	} {
		c, out, errOut := newTestCLI("")
		fake := tc.fake
		c.remover = &fake
		code := c.run(t.Context(), strings.Fields(tc.line))
		all := out.String() + errOut.String()
		if code != tc.code || fake.asked != tc.asked || !strings.Contains(all, tc.says) {
			t.Errorf("%s: çıkış %d, istek %q\n%s", tc.line, code, fake.asked, all)
		}
		if tc.fake.err != nil && strings.Contains(all, "gone from this server") {
			t.Errorf("%s: başarısız kaldırma başarı diye yazıldı", tc.line)
		}
	}
}

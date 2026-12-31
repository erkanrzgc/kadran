package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
)

func TestBackupRestore(t *testing.T) {
	const name, safety = "kadran-20261230T120000Z.db", "pre-restore-20261230T130000Z.db"
	for _, tc := range []struct {
		args   []string
		safety string
		err    error
		code   int
		want   string
		opts   bootstrap.KeyOptions
	}{
		{[]string{name, "root@srv.example"}, safety, nil, ExitOK, "kept in " + safety, bootstrap.KeyOptions{Host: "root@srv.example"}},
		{[]string{"-sudo", serverBackupDir + name, "ops@srv.example:2222"}, "", nil, ExitOK, "running again", bootstrap.KeyOptions{Host: "ops@srv.example", Port: 2222, Sudo: true}},
		{[]string{name, "root@srv.example"}, "", errors.New("the previous state is back"), ExitError, "previous state is back", bootstrap.KeyOptions{Host: "root@srv.example"}},
		{[]string{"../kadran.db", "root@srv.example"}, "", nil, ExitUsage, "backup list", bootstrap.KeyOptions{}},
		{[]string{"/etc/" + name, "root@srv.example"}, "", nil, ExitUsage, "backup list", bootstrap.KeyOptions{}},
		{[]string{name}, "", nil, ExitUsage, "backup restore", bootstrap.KeyOptions{}},
		{[]string{name, "unix:///run/kadran/api.sock"}, "", nil, ExitError, "root@server", bootstrap.KeyOptions{}},
	} {
		c, out, errOut := newTestCLI("")
		var got bootstrap.KeyOptions
		asked := ""
		c.restoreBackup = func(_ context.Context, o bootstrap.KeyOptions, n string) (string, error) {
			got, asked = o, n
			return tc.safety, tc.err
		}
		code := c.run(t.Context(), append([]string{"backup", "restore"}, tc.args...))
		if all := out.String() + errOut.String(); code != tc.code || !strings.Contains(all, tc.want) || tc.err != nil && strings.Contains(all, "running again") {
			t.Errorf("%v: çıkış %d\n%s", tc.args, code, all)
		}
		if got.Host != tc.opts.Host || got.Port != tc.opts.Port || got.Sudo != tc.opts.Sudo || (asked == name) != (tc.opts.Host != "") {
			t.Errorf("%v: hedef %+v, yedek %q", tc.args, got, asked)
		}
	}
}

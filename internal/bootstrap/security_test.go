package bootstrap

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestSecurityArguments(t *testing.T) {
	for _, tc := range []struct{ verb, value, want string }{
		{"unban", "::ffff:192.0.2.3", "'::ffff:192.0.2.3'"},
		{"unban", "2001:DB8::001", "'2001:db8::1'"},
		{"unban", "fe80::1%eth0", ""}, {"unban", "", ""}, {"updates", "--install", ""},
		{"unban", "1.2.3.4\n", ""}, {"bans", "install", ""}, {"other", "", ""},
	} {
		var remote string
		o := KeyOptions{Host: "root@server", Command: func(ctx context.Context, name string, args ...string) *exec.Cmd {
			remote = args[len(args)-1]
			return exec.Command("kadran-test-no-such-program")
		}}
		err := Security(context.Background(), o, tc.verb, tc.value, io.Discard)
		if err == nil || (tc.want == "") != (remote == "") || !strings.HasSuffix(remote, tc.want) || tc.value != "" && strings.Contains(err.Error(), tc.value) {
			t.Errorf("%s %q: %v, komut uzunluğu %d", tc.verb, tc.value, err, len(remote))
		}
	}
}

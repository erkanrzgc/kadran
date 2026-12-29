package console

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCodeCommandsMatchRenderer(t *testing.T) {
	src, err := os.ReadFile("../../src/renderer/lib/consoleRedact.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(src), "const CODE_COMMANDS")
	table, _, _ := strings.Cut(rest, "};")
	entries := regexp.MustCompile(`"([^"]+)":\s*([0-9]+)`).FindAllStringSubmatch(table, -1)
	renderer := make(map[string]int)
	for _, entry := range entries {
		n, err := strconv.Atoi(entry[2])
		if err != nil {
			t.Fatal(err)
		}
		renderer[entry[1]] = n
	}
	if renderer["app auto-deploy"] != 2 || !maps.Equal(renderer, codeCommands) {
		t.Fatalf("Go=%v TS=%v", codeCommands, renderer)
	}
}

// Taze kod isteyen her yöntemin komutu codeCommands'ta: yeni bir komut
// unutulursa satırına yazılan kod geçmişte açık kalırdı.
func TestCodeCommandsCoverFreshCodeMethods(t *testing.T) {
	src, err := os.ReadFile("../../../internal/api/freshcode.go")
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]string{
		"DeleteDatabase": "db delete", "BackupDatabase": "db backup", "RestoreDatabase": "db restore", "UpgradeDatabase": "db upgrade",
		"DeleteRedis": "redis delete", "BackupRedis": "redis backup", "RestoreRedis": "redis restore", "UpgradeRedis": "redis upgrade",
		"BackupApp": "app backup", "RestoreApp": "app restore", "SetAutoDeploy": "app auto-deploy", "CreateBackup": "backup create",
		"StartGitHubConnect": "github connect", "DisconnectGitHub": "github disconnect",
	}
	methods := regexp.MustCompile(`KadranService_(\w+)_FullMethodName:\s+true`).FindAllStringSubmatch(string(src), -1)
	if len(methods) != len(commands) {
		t.Errorf("%d yöntem taze kod istiyor, %d komut yazılı", len(methods), len(commands))
	}
	for _, m := range methods {
		if _, ok := codeCommands[commands[m[1]]]; !ok {
			t.Errorf("%s: komutu (%q) codeCommands'ta yok", m[1], commands[m[1]])
		}
	}
}

func TestUpdateValuesMatchRenderer(t *testing.T) {
	src, err := os.ReadFile("../../src/renderer/lib/consoleRedact.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]*regexp.Regexp{"UPDATE_VALUE": updateValue, "COMMON_VALUE": commonValue, "CODE_SHAPE": codeShape, "APP_NAME": appName} {
		_, rest, _ := strings.Cut(string(src), "const "+name+" = /")
		if got, _, _ := strings.Cut(rest, "/;"); got != want.String() {
			t.Errorf("%s: Go=%s TS=%s", name, want, got)
		}
	}
}

// Aynı örnekleri test/console-redact.test.ts de koşar: blok başlığı ile geçmiş ayrışmasın.
func TestRedactSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/redact.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Line, Want string }
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 20 {
		t.Fatalf("%d örnek, %v", len(cases), err)
	}
	for _, c := range cases {
		args, err := ParseLine(c.Line)
		if err != nil {
			t.Errorf("%q: %v", c.Line, err)
		} else if got := Redact(args); got != c.Want {
			t.Errorf("%q: got %q, want %q", c.Line, got, c.Want)
		}
	}
}

func TestRedactSecurityUnban(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"security unban 192.0.2.1", "security unban ***"},
		{"kadran security unban -sudo 2001:db8::1 root@host", "kadran security unban -sudo *** root@host"},
		{"security unban -s prod -sudo 999.0.0.1", "security unban -s prod -sudo ***"},
		{"security unban --sudo=true -s=prod fe80::1%eth0", "security unban --sudo=true -s=prod ***"},
		{"security --s prod unban invalid --sudo", "security --s prod unban *** --sudo"},
		{"kadran security unban -bad=value --s=prod", "kadran security unban *** --s=prod"},
		{"security unban -- -sudo", "security unban -- ***"},
		{"security unban -sudo -s prod", "security unban -sudo -s prod"},
		{"security bans root@host", "security bans root@host"},
	} {
		args, err := ParseLine(tc.line)
		if err != nil {
			t.Fatal(err)
		}
		if got := Redact(args); got != tc.want {
			t.Errorf("%q: %q, beklenen %q", tc.line, got, tc.want)
		}
		if strings.Join(args, " ") != tc.line {
			t.Errorf("komut değişti: %q", args)
		}
	}
}

func TestRedact(t *testing.T) {
	args := []string{"app", "create", "-env", "A=1", "-env=B=2", "--env", "C=3", "--env=D", "web"}
	want := "app create -env A=*** -env=B=*** --env C=*** --env=*** web"
	got := Redact(args)
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, secret := range []string{"1", "2", "3", "D"} {
		for _, tok := range strings.Fields(got) {
			if tok == secret || strings.HasSuffix(tok, "="+secret) {
				t.Errorf("değer %q sızdı: %q", secret, got)
			}
		}
	}
}

// -build-arg değerleri de -env gibi arıtılır: Go'nun flag paketinin kabul
// ettiği her yazımda (tek/çift tire, ayrı ya da "=" ile, tekrarlı).
func TestRedactBuildArg(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"app", "create", "-build-arg", "NPM_TOKEN=s3cr3t", "web"}, "app create -build-arg NPM_TOKEN=*** web"},
		{[]string{"app", "create", "-build-arg=NPM_TOKEN=s3cr3t", "web"}, "app create -build-arg=NPM_TOKEN=*** web"},
		{[]string{"app", "create", "--build-arg", "NPM_TOKEN=s3cr3t", "web"}, "app create --build-arg NPM_TOKEN=*** web"},
		{[]string{"app", "create", "--build-arg=NPM_TOKEN=s3cr3t", "web"}, "app create --build-arg=NPM_TOKEN=*** web"},
		{[]string{"app", "create", "-build-arg", "A=s3cr3t", "--build-arg=B=s3cr3t", "-env", "C=s3cr3t", "web"}, "app create -build-arg A=*** --build-arg=B=*** -env C=*** web"},
		{[]string{"app", "create", "-build-arg", "s3cr3t", "web"}, "app create -build-arg *** web"},
		{[]string{"app", "create", "-build-arg=s3cr3t", "web"}, "app create -build-arg=*** web"},
	}
	for _, c := range cases {
		got := Redact(c.args)
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.args, got, c.want)
		}
		if strings.Contains(got, "s3cr3t") {
			t.Errorf("%q: değer sızdı: %q", c.args, got)
		}
	}
}

func TestRedactQuotesWordsWithSpacesOrQuotes(t *testing.T) {
	got := Redact([]string{"app", "create", "a b", `x"y`, ""})
	want := `app create "a b" "x\"y" ""`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRedactTrailingEnvFlagWithoutValue(t *testing.T) {
	if got := Redact([]string{"app", "create", "-env"}); got != "app create -env" {
		t.Errorf("got %q", got)
	}
}

// login ve totp alt komutlarına yazılan konumsal değerler (kod, kurtarma
// kodu) -env değeri gibi arıtılır; olağan komutlar değişmez.
func TestRedactLoginAndTotpPositionals(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"login", "123456"}, "login ***"},
		{[]string{"login", "-recovery", "ABCD-EFGH"}, "login -recovery ***"},
		{[]string{"login", "-recovery=ABCD-EFGH"}, "login -recovery=***"},
		{[]string{"kadran", "login", "123456"}, "kadran login ***"},
		{[]string{"totp", "disable", "123456"}, "totp disable ***"},
		{[]string{"totp", "enable", "123456"}, "totp enable ***"},
		{[]string{"session", "policy", "7d"}, "session policy 7d"},
		{[]string{"session", "policy", "7d", "123456"}, "session policy 7d ***"},
		{[]string{"kadran", "session", "policy", "ssh", "AAAAA-BBBBB"}, "kadran session policy ssh ***"},
		{[]string{"session", "policy", "123456"}, "session policy ***"},
		{[]string{"session", "policy", "-recovery=AAAAA-BBBBB", "8h"}, "session policy -recovery=*** ***"},
		{[]string{"session"}, "session"},
		{[]string{"login"}, "login"},
		{[]string{"cloudflare", "connect"}, "cloudflare connect"},
		{[]string{"cloudflare", "connect", "cf-Anahtar_0123456789"}, "cloudflare connect ***"},
		{[]string{"kadran", "cloudflare", "connect", "-token", "-cf0123456789"}, "kadran cloudflare connect *** ***"},
		{[]string{"cloudflare", "cf-Anahtar_0123456789"}, "cloudflare ***"},
		{[]string{"backup", "create", "123456"}, "backup create ***"},
		{[]string{"backup", "create", "123", "456"}, "backup create *** ***"},
		{[]string{"kadran", "github", "disconnect", "ABCDE-FGHIJ"}, "kadran github disconnect ***"},
		{[]string{"github", "connect", "-recovery=abcde-fghij"}, "github connect -recovery=***"},
		{[]string{"app", "delete", "hello-world"}, "app delete hello-world"},
		{[]string{"app", "auto-deploy", "on", "hello-world", "123456"}, "app auto-deploy on hello-world ***"},
		{[]string{"kadran", "app", "auto-deploy", "off", "web", "abcde-fghij"}, "kadran app auto-deploy off web ***"},
		{[]string{"app", "auto-deploy", "on", "123456"}, "app auto-deploy on ***"},
		{[]string{"app", "auto-deploy", "abcde-fghij", "123456"}, "app auto-deploy *** ***"},
		{[]string{"app", "update", "-branch=login-fixes", "web"}, "app update -branch=login-fixes web"},
		{[]string{"app", "update", "-branch", "login-fixes", "web", "123456"}, "app update -branch login-fixes web ***"},
		{[]string{"app", "update", "--replicas", "2", "web", "a@host", "ABCDE-FGHIJ"}, "app update --replicas 2 web a@host ***"},
		{[]string{"app", "update", "-www", "123456", "web"}, "app update -www *** web"},
		{[]string{"app", "update", "-branch", "main", "-code", "123456", "web"}, "app update -branch main -code *** web"},
		{[]string{"app", "update", "-branch=main", "web", "ABCDEFGHIJ"}, "app update -branch=main web ***"},
		{[]string{"backup", "create", "abcdefghij"}, "backup create ***"},
		{[]string{"backup", "create", "-s", "production"}, "backup create -s production"},
		{[]string{"backup", "create", "-s=production", "ABCDEFGHIJ"}, "backup create -s=production ***"},
		{[]string{"db", "upgrade", "-timeout", "30m", "storefront", "123456"}, "db upgrade -timeout 30m storefront ***"},
		{[]string{"app", "update", "-www=1", "web"}, "app update -www=1 web"},
		{[]string{"app", "update", "-www=123456", "web"}, "app update -www=*** web"},
		{[]string{"app", "delete", "-branch", "123456", "web"}, "app delete -branch *** web"},
		{[]string{"app", "delete", "123456", "123456"}, "app delete *** ***"},
		{[]string{"app", "delete", "-live", "web", "123456"}, "app delete -live web ***"},
		{[]string{"app", "delete", "-recovery", "abcde-fghij", "web"}, "app delete -recovery *** web"},
		{[]string{"app", "delete", "ABCDE-FGHIJ", "web"}, "app delete *** web"},
		{[]string{"db", "delete", "-skip-backup", "hello-world"}, "db delete -skip-backup hello-world"},
		{[]string{"app", "delete", "web", "a@host"}, "app delete web a@host"},
		{[]string{"db", "delete", "-skip-backup", "web", "123 456"}, "db delete -skip-backup web ***"},
		{[]string{"redis", "restore", "web", "20261227", "123456"}, "redis restore web 20261227 ***"},
		{[]string{"backup"}, "backup"},
		{[]string{"app", "list"}, "app list"},
		{[]string{"deploy", "web"}, "deploy web"},
		{[]string{"app", "create", "-env", "A=1", "web"}, "app create -env A=*** web"},
	}
	for _, c := range cases {
		if got := Redact(c.args); got != c.want {
			t.Errorf("%q: got %q, want %q", c.args, got, c.want)
		}
	}
}

// CLI'ın reddedeceği yazımda da adres geçmişe düşmez.
func TestRedactUnbanMisspelled(t *testing.T) {
	for _, line := range []string{
		"security unban -foo 192.0.2.7",
		"security unban -foo=192.0.2.7",
		"security unban -sudo -foo 192.0.2.7 root@server",
		"security unban nonsense 192.0.2.7",
		"security unban -sudo=192.0.2.7",
		"security unban -sudo=192.0.2.7@host",
		"security unban 192.0.2.7@host",
		"kadran kadran security unban 192.0.2.7",
		`security unban "root@host 192.0.2.7"`,
		"kadran security unban -- 192.0.2.7 192.0.2.7",
	} {
		words, err := ParseLine(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := Redact(words); strings.Contains(got, "192.0.2.7") {
			t.Errorf("Redact(%q) = %q", line, got)
		}
	}
}

// Çalıştırma yolu iki öneki atar; arıtma da ikisini tanır.
func TestRedactDoublePrefix(t *testing.T) {
	for _, line := range []string{"kadran kadran login 123456", "kadran kadran app delete web -code 123456"} {
		words, err := ParseLine(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := Redact(words); strings.Contains(got, "123456") {
			t.Errorf("Redact(%q) = %q", line, got)
		}
	}
}

func TestCloudflareCommandsMatchRenderer(t *testing.T) {
	src, err := os.ReadFile("../../src/renderer/lib/consoleRedact.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, tail, _ := strings.Cut(string(src), "const CLOUDFLARE_COMMANDS = ")
	list, _, _ := strings.Cut(tail, ";")
	var got []string
	if json.Unmarshal([]byte(list), &got) != nil || !slices.Equal(got, cloudflareCommands) {
		t.Fatalf("Go=%v TS=%v", cloudflareCommands, list)
	}
}

func TestPreviewEnvRedacted(t *testing.T) {
	for _, args := range [][]string{{"-preview-env", "KEY=private"}, {"--preview-env=KEY=private"}} {
		if strings.Contains(Redact(append([]string{"app", "update"}, args...)), "private") {
			t.Fatal("preview secret")
		}
	}
}

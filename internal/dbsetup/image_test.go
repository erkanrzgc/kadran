package dbsetup

import (
	"os"
	"strings"
	"testing"
)

// Değişken adları, türler ve bağ noktası iki dilde yazılı; biri değişirse
// kurulum ancak gerçek sunucuda bozulurdu.
func TestImageAgreesWithTheConstants(t *testing.T) {
	script, err := os.ReadFile("../../deploy/postgres/entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("../../" + dockerfile); err != nil {
		t.Error(err)
	}
	for _, want := range []string{
		"${" + envMode + ":-}", "$" + envAdminPassword + "\"", "$" + envAppPassword + "\"", "$" + envJobToken + "\"",
		"\n" + modeServer + ") ", "\n" + modeCheck + ") ", "\n" + modeExisting + ")\n", "ROOT=" + dataMount + "\n",
		"-h db -U app -d app",
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("giriş betiğinde %q yok", want)
		}
	}
}

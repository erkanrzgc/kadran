package cli

import (
	"bytes"
	"strings"
	"testing"
)

// Konsol, yanıtın gizleneceğini istemin sonundan anlıyor (HiddenPrompt).
func TestSecretPromptIsMarkedHidden(t *testing.T) {
	var errOut bytes.Buffer
	c := &cli{stdin: strings.NewReader("abcd\n\na@b.c\n"), stderr: &errOut}
	got, err := c.promptSecret("app password")
	if err != nil || got != "abcd" {
		t.Fatalf("%q, %v", got, err)
	}
	if errOut.String() != "app password (hidden): " {
		t.Fatalf("istem %q", errOut.String())
	}
	if _, err := c.promptSecret("app password"); err == nil || err.Error() != "no app password entered" {
		t.Fatalf("boş yanıt: %v", err)
	}
	errOut.Reset()
	if _, err := c.prompt("Gmail address"); err != nil || strings.HasSuffix(errOut.String(), HiddenPrompt) {
		t.Fatalf("düz istem gizli sayıldı: %q, %v", errOut.String(), err)
	}
}

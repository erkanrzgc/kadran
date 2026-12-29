package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// HiddenPrompt, gizli yanıt isteyen istemin sonudur. Masaüstü konsolu yanıtı
// gizleyeceğini buradan anlar.
const HiddenPrompt = " (hidden): "

// promptSecret, prompt gibi sorar ama terminalde yazılanı göstermez. stdin
// terminal değilse (masaüstü konsolu, boru) düz satır okur: konsol yanıtı
// zaten ne yankılıyor ne saklıyor (K-169).
func (c *cli) promptSecret(label string) (string, error) {
	f, ok := c.stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return c.ask(label, HiddenPrompt)
	}
	fd := int(f.Fd())
	before, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("could not hide the %s: %w", label, err)
	}
	fmt.Fprint(c.stderr, label+HiddenPrompt)
	type result struct {
		text []byte
		err  error
	}
	got := make(chan result, 1)
	go func() {
		text, err := term.ReadPassword(fd)
		got <- result{text, err}
	}()
	var r result
	select {
	case r = <-got:
	case <-c.done:
		// Okuma kesilemiyor; yankı geri açılmazsa kabuk görünmez kalırdı.
		_ = term.Restore(fd, before)
		r.err = context.Canceled
	}
	fmt.Fprintln(c.stderr)
	if r.err != nil {
		return "", fmt.Errorf("could not read the %s: %w", label, r.err)
	}
	if text := strings.TrimSpace(string(r.text)); text != "" {
		return text, nil
	}
	return "", errors.New("no " + label + " entered")
}

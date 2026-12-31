package bootstrap

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"

	"filippo.io/age"
)

func TestReadVaultKey(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		opts KeyOptions
		call string
	}{
		{KeyOptions{Host: "root@srv.example"}, "vault-key"},
		{KeyOptions{Host: "ops@srv.example", Port: 2222, Sudo: true}, "vault-key sudo"},
	} {
		log := sahteSSH(t, map[string]string{fakeVaultKeyEnv: id.String()})
		got, err := ReadVaultKey(context.Background(), tc.opts)
		if err != nil || got.String() != id.String() {
			t.Fatalf("%+v: %v", tc.opts, err)
		}
		if calls := cagrilar(t, log); len(calls) != 1 || calls[0] != tc.call {
			t.Errorf("çağrılar %v", calls)
		}
	}
}

// Anahtar olmayan, uzun ya da yarım yanıt reddedilir; yanıt hata metnine girmez.
func TestReadVaultKeyRefusesOtherAnswers(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	secret := id.String()
	for name, tc := range map[string]struct{ answer, rc, want string }{
		"bos":       {"", "", "valid vault key"},
		"bozuk":     {secret[:len(secret)-1], "", "valid vault key"},
		"iki satir": {secret + "\n" + secret, "", "valid vault key"},
		"uzun":      {secret + strings.Repeat("\n", maxVaultKeyFile), "", "too large"},
		"yok":       {secret, "3", "sunucu dedi ki"},
		"hata":      {secret, "1", "code 1"},
		"ag":        {secret, "255", "could not connect"},
	} {
		t.Run(name, func(t *testing.T) {
			sahteSSH(t, map[string]string{fakeVaultKeyEnv: tc.answer, fakeVaultKeyRCEnv: tc.rc})
			got, err := ReadVaultKey(context.Background(), KeyOptions{Host: "root@srv.example"})
			if err == nil || got != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("hata %v", err)
			}
			if strings.Contains(err.Error(), "AGE-SECRET") || strings.Contains(err.Error(), secret[20:40]) {
				t.Error("anahtar hata metninde")
			}
		})
	}
	if _, err := ReadVaultKey(context.Background(), KeyOptions{Host: "-oProxyCommand=x"}); err == nil {
		t.Error("seçenek gibi hedef kabul edildi")
	}
}

func TestRemoteVaultKeyParses(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash yok: %v", err)
	}
	if out, err := exec.Command(bash, "-n", "-c", remoteVaultKey).CombinedOutput(); err != nil {
		t.Fatalf("betik ayrışmıyor: %v\n%s", err, out)
	}
}

// os/exec çıktıyı io.Copy ile taşır; o, varsa ReadFrom'u Write'ın yerine çağırır.
func TestCappedBufferHoldsUnderCopy(t *testing.T) {
	var b cappedBuffer
	n, err := io.Copy(&b, io.LimitReader(neverEnding('x'), 1<<20))
	if err != nil || n != 1<<20 {
		t.Fatalf("%d %v", n, err)
	}
	if b.Len() != maxVaultKeyFile+1 {
		t.Errorf("saklanan %d bayt", b.Len())
	}
}

type neverEnding byte

func (c neverEnding) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(c)
	}
	return len(p), nil
}

package win

import (
	"testing"
	utf16enc "unicode/utf16"
	"unsafe"
)

// Windows'un NOTIFYICONDATAW'ı (amd64): kayan bir alan bildirimi bozar.
func TestNotifyIconDataLayout(t *testing.T) {
	var d notifyIconData
	got := []uintptr{unsafe.Sizeof(d), unsafe.Offsetof(d.Icon), unsafe.Offsetof(d.Tip), unsafe.Offsetof(d.Info), unsafe.Offsetof(d.InfoTitle), unsafe.Offsetof(d.BalloonIcon)}
	want := []uintptr{976, 32, 40, 304, 820, 968}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("yerleşim %v, beklenen %v", got, want)
		}
	}
}

func TestCopyTextKeepsRoomAndWholeCharacters(t *testing.T) {
	for _, c := range []struct{ text, want string }{{"abc", "abc"}, {"abcdef", "abcd"}, {"abc😀", "abc"}, {"ab😀", "ab😀"}, {"", ""}} {
		dst := []uint16{9, 9, 9, 9, 9}
		clear(dst)
		copyText(dst, c.text)
		if dst[4] != 0 {
			t.Errorf("%q: kapanış sıfırı yok", c.text)
		}
		n := 0
		for n < len(dst) && dst[n] != 0 {
			n++
		}
		if got := string(utf16enc.Decode(dst[:n])); got != c.want {
			t.Errorf("%q → %q, beklenen %q", c.text, got, c.want)
		}
	}
}

// Pencere açılıp kapanır; bildirim gösterilmez.
func TestNotifierOpensAndCloses(t *testing.T) {
	n, err := NewNotifier(func() {})
	if err != nil {
		t.Fatal(err)
	}
	n.Close()
	if n.added.Load() {
		t.Error("simge kaldı")
	}
}

package guardstatus

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link, fifo := filepath.Join(dir, "link"), filepath.Join(dir, "fifo")
	if err := os.WriteFile(target, []byte(line(sample)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, fifo} {
		ch := make(chan Status, 1)
		go func() { ch <- Read(path, time.Unix(1700000000, 0)) }()
		select {
		case s := <-ch:
			if s.Report != Unreadable {
				t.Errorf("%s: %+v", path, s)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("okuma takıldı", path)
		}
	}
}

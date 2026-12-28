package notifystatus

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestReadSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "status")
	link := filepath.Join(dir, "link")
	fifo := filepath.Join(dir, "fifo")
	if err := os.WriteFile(path, []byte(line("v1 1700000000 gmail:ok:0")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{link, fifo} {
		done := make(chan Status, 1)
		go func() { done <- Read(name, time.Unix(1700000000, 0)) }()
		select {
		case got := <-done:
			if got.GetReport() != pb.NotifyReport_NOTIFY_REPORT_UNREADABLE {
				t.Errorf("%s: %v", name, got)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s beklemede kaldı", name)
		}
	}
}

//go:build unix

package notifystatus

import (
	"os"

	"golang.org/x/sys/unix"
)

func openStatus(path string) (*os.File, error) {
	// Türü açılan dosyadan sınayacağız. O zamana kadar FIFO'da yazıcı
	// beklemeyelim ve son bileşendeki simgesel bağı izlemeyelim.
	return os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
}

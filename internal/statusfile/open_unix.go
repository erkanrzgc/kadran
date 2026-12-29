//go:build unix

package statusfile

import (
	"os"
	"syscall"
)

func openStatus(path string) (*os.File, error) {
	// Türü açılan dosyadan sınayacağız. O zamana kadar FIFO'da yazıcı
	// beklemeyelim ve son bileşendeki simgesel bağı izlemeyelim.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
}

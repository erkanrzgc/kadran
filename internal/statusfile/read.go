// Package statusfile, systemd'nin açtığı sabit boyutlu durum kayıtlarını okur.
package statusfile

import (
	"io"
	"os"
	"strings"
)

// Read, son LF ve boşluk dolgusunu çıkarır. Eksik dosya yalnız açılışta ayırt edilir.
func Read(path string, size int64) (string, error) {
	f, err := openStatus(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || size <= 0 || !info.Mode().IsRegular() || info.Size() != size {
		return "", os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil || int64(len(data)) != size || data[size-1] != '\n' {
		return "", os.ErrInvalid
	}
	return strings.TrimRight(string(data[:size-1]), " "), nil
}

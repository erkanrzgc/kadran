// Package statusfile, systemd'nin açtığı sabit boyutlu durum kayıtlarını okur.
package statusfile

import (
	"io"
	"os"
	"strings"
)

// Read, son LF ve boşluk dolgusunu çıkarır. Eksik dosya yalnız açılışta ayırt edilir.
func Read(path string, size int64) (string, error) {
	return read(path, size, size)
}

// ReadLine, dolgusuz yazılıp yerine taşınan kaydı okur: tek satır, en çok limit bayt.
func ReadLine(path string, limit int64) (string, error) {
	line, err := read(path, 1, limit)
	if err == nil && strings.Contains(line, "\n") {
		return "", os.ErrInvalid
	}
	return line, err
}

func read(path string, least, most int64) (string, error) {
	f, err := openStatus(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || least <= 0 || !info.Mode().IsRegular() || info.Size() < least || info.Size() > most {
		return "", os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, most+1))
	size := int64(len(data))
	if err != nil || size < least || size > most || data[size-1] != '\n' {
		return "", os.ErrInvalid
	}
	return strings.TrimRight(string(data[:size-1]), " "), nil
}

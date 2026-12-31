package main

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// SaveFile, yerini kullanıcıya sorar ve dosyayı yazar. Kutu var olan dosyanın
// üstüne yazmayı kendisi sorar.
func (h *host) SaveFile(name string, body []byte) (bool, error) {
	path, err := pickSave(h.context(), name)
	if err != nil {
		return false, fmt.Errorf("could not open the file window: %w", err)
	}
	if path == "" {
		return false, nil
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return false, fmt.Errorf("could not save the file: %w", err)
	}
	return true, nil
}

// OpenFile, kullanıcının seçtiği dosyayı en çok max bayt okur.
func (h *host) OpenFile(max int64) ([]byte, error) {
	path, err := pickOpen(h.context())
	if err != nil {
		return nil, fmt.Errorf("could not open the file window: %w", err)
	}
	if path == "" {
		return nil, nil
	}
	return readLimited(path, max)
}

func readLimited(path string, max int64) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // yolu kullanıcı Windows'un kendi kutusunda seçti
	if err != nil {
		return nil, fmt.Errorf("could not read the file: %w", err)
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, fmt.Errorf("could not read the file: %w", err)
	}
	if int64(len(body)) > max {
		return nil, errors.New("the file is too large")
	}
	return body, nil
}

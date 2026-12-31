//go:build windows && smoke

package main

import (
	"context"
	"os"
	"path/filepath"
)

// Duman testi Windows'un dosya kutusunu açamaz; dosya testin kendi dizinindedir.
func smokeFile() string { return filepath.Join(smokeUserData(), "kadran-settings.json") }

func pickSave(context.Context, string) (string, error) { return smokeFile(), nil }

func pickOpen(context.Context) (string, error) {
	if _, err := os.Stat(smokeFile()); err != nil {
		return "", nil //nolint:nilerr // dosya yoksa kutuda vazgeçilmiş sayılır
	}
	return smokeFile(), nil
}

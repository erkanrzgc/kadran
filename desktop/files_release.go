//go:build windows && !smoke

package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var settingsFilter = []runtime.FileFilter{{DisplayName: "JSON (*.json)", Pattern: "*.json"}}

func pickSave(ctx context.Context, name string) (string, error) {
	return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{DefaultFilename: name, Filters: settingsFilter})
}

func pickOpen(ctx context.Context) (string, error) {
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{Filters: settingsFilter})
}

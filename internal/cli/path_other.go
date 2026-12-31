//go:build !windows

package cli

import "errors"

func expandPath(s string) string { return s }

func editUserPath(func(string) (string, bool)) (bool, error) {
	return false, errors.New("only for Windows; elsewhere add the folder to PATH in your shell's profile")
}

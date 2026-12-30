package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func expandPath(s string) string {
	out, err := registry.ExpandString(s)
	if err != nil {
		return s
	}
	return out
}

// editUserPath, HKCU\Environment'taki Path'i olduğu gibi okur (değişkenler
// açılmadan) ve türünü koruyarak yazar. KADRAN_PATH_KEY testler içindir
// (scripts/get-kadran.ps1'deki gibi).
func editUserPath(edit func(raw string) (string, bool)) (bool, error) {
	name, test := os.LookupEnv("KADRAN_PATH_KEY")
	if name = strings.TrimPrefix(name, `HKCU:\`); name == "" {
		name, test = "Environment", false
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, fmt.Errorf("could not open the user's environment: %w", err)
	}
	defer func() { _ = k.Close() }()
	raw, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.EXPAND_SZ
	} else if err != nil {
		return false, fmt.Errorf("could not read the user Path: %w", err)
	}
	next, changed := edit(raw)
	if !changed {
		return false, nil
	}
	set := k.SetExpandStringValue
	if kind == registry.SZ {
		set = k.SetStringValue
	}
	if err := set("Path", next); err != nil {
		return false, fmt.Errorf("could not write the user Path: %w", err)
	}
	if !test {
		announceEnvironment()
	}
	return true, nil
}

// announceEnvironment, açık programlara ortamın değiştiğini duyurur: yeni açılan
// terminal Path'i Gezgin'den alır. Duyuru gitmezse Path oturum açılınca yenilenir.
func announceEnvironment() {
	const (
		broadcast     = 0xffff
		settingChange = 0x001a
		abortIfHung   = 0x0002
		waitMS        = 2000
	)
	what, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(what)), abortIfHung, waitMS, 0) //nolint:gosec // Windows çağrısı metnin adresini ister
}

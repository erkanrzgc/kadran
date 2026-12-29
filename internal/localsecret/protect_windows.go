package localsecret

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Protected, değerin diskte mühürlü durduğunu söyler.
const Protected = true

// Protect, değeri bu Windows hesabına mühürler (DPAPI).
func Protect(b []byte) ([]byte, error) { return dpapi(b, true) }

// Unprotect, Protect'in tersidir; başka bir hesapta hata verir.
func Unprotect(b []byte) ([]byte, error) { return dpapi(b, false) }

func dpapi(b []byte, encrypt bool) ([]byte, error) {
	if len(b) == 0 || uint64(len(b)) > 1<<32-1 {
		return nil, errors.New("invalid size")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

package fleet

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platform() (cipherFunc, cipherFunc) {
	return func(b []byte) ([]byte, error) { return protect(b, true) }, func(b []byte) ([]byte, error) { return protect(b, false) }
}

func protect(b []byte, encrypt bool) ([]byte, error) {
	if len(b) == 0 || uint64(len(b)) > 1<<32-1 {
		return nil, errors.New("invalid fleet size")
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

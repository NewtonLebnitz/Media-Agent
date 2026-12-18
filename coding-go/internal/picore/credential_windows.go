package picore

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Read only a caller-selected binary DPAPI record. No environment secret,
// registry entry, Git helper, plaintext fallback or provider URL override.
func savedKey(path string) ([]byte, error) {
	bad := errors.New("cannot open a valid current-user DPAPI key file")
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".dpapi" {
		return nil, bad
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 64 || info.Size() > 4096 {
		return nil, bad
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, bad
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(info, st) || !singleFile(f) {
		return nil, bad
	}
	data, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || int64(len(data)) != info.Size() {
		return nil, bad
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil || out.Data == nil {
		return nil, bad
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	raw := unsafe.Slice(out.Data, int(out.Size))
	defer clear(raw)
	if len(raw) < 12 || len(raw) > 256 {
		return nil, bad
	}
	for _, c := range raw {
		if c < 33 || c > 126 {
			return nil, bad
		}
	}
	return append([]byte(nil), raw...), nil
}

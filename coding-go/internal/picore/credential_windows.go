package picore

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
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

func storeKey(path string, key []byte) error {
	if !keyBytes(key) || !filepath.IsAbs(path) || filepath.Ext(path) != ".dpapi" {
		return errScope
	}
	in := windows.DataBlob{Size: uint32(len(key)), Data: &key[0]}
	var out windows.DataBlob
	if windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil || out.Data == nil {
		return errScope
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(unsafe.Slice(out.Data, int(out.Size)))
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e == nil {
		got, err := savedKey(path)
		defer clear(got)
		if err == nil && bytes.Equal(got, key) {
			return nil
		}
	}
	os.Remove(path)
	return errScope
}
func systemCopy(text string) error {
	raw, e := windows.UTF16FromString(text)
	if e != nil {
		return errScope
	}
	// clip.exe consumes UTF-16LE on a pipe. Resolve the trusted system binary
	// directly, without looking up programs in a project or starting a shell.
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	cmd := exec.Command(filepath.Join(dir, "clip.exe"))
	cmd.Dir = dir
	cmd.Env = []string{"SystemRoot=" + filepath.Dir(dir)}
	cmd.Stdin = bytes.NewReader(unsafe.Slice((*byte)(unsafe.Pointer(&raw[0])), 2*(len(raw)-1)))
	return cmd.Run()
}

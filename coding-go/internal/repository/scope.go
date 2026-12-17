//go:build linux

// Package repository exposes a bounded read-only Go source tree.
package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const MaxFile = 128 << 10
const MaxEntries = 256

var ErrScope = errors.New("unavailable or changed source scope")
var ErrWide = errors.New("scope too large or too deep; select a smaller directory")

type Entry struct {
	ID, Path string
	Size     int64
	identity string
}
type Scope struct {
	root              *os.Root
	Key               string
	Items             []Entry
	Entries, Excluded int
}

func (s *Scope) Close()       { s.root.Close() }
func Hash(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func identity(fi os.FileInfo) string {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d/%d", st.Dev, st.Ino, st.Size, st.Ctim.Sec, st.Ctim.Nsec, st.Mtim.Sec, st.Mtim.Nsec)
}
func allowed(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && utf8.ValidString(name) && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "\\:") && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}
func Single(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && st.Nlink == 1
}

// Roots must be explicit and disjoint. The caller owns both trusted directories.
// No symlink in the source path is followed, including intermediate directories.
func Discover(ctx context.Context, base, state, task string, limit int) (*Scope, error) {
	if !filepath.IsAbs(base) || filepath.Clean(base) != base || base == "/" || !filepath.IsAbs(state) || base == state || strings.HasPrefix(base, state+"/") || strings.HasPrefix(state, base+"/") {
		return nil, ErrScope
	}
	for _, dir := range []string{base, state} {
		canon, e := filepath.EvalSymlinks(dir)
		if e != nil || canon != dir {
			return nil, ErrScope
		}
	}
	for _, p := range strings.Split(base, "/") {
		if p == ".runtime" || p == ".git" {
			return nil, ErrScope
		}
	}
	root, e := os.OpenRoot(base)
	if e != nil {
		return nil, ErrScope
	}
	s := &Scope{root: root}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	info, e := root.Stat(".")
	if e != nil || identity(info) == "" {
		return nil, ErrScope
	}
	scopeHash := sha256.New()
	fmt.Fprintf(scopeHash, "%s\x00%s\x00%s\x00", task, base, identity(info))
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if depth > 6 {
			return ErrWide
		}
		f, e := root.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
		if e != nil {
			return ErrScope
		}
		defer f.Close()
		// A nested repository is outside the declared view.
		if dir != "." {
			if _, err := root.Lstat(filepath.Join(dir, ".git")); err == nil {
				s.Excluded++
				return nil
			} else if !os.IsNotExist(err) {
				return ErrScope
			}
		}
		names, e := f.Readdirnames(min(limit, MaxEntries) - s.Entries + 1)
		if e != nil && e != io.EOF {
			return ErrScope
		}
		s.Entries += len(names)
		if s.Entries > min(limit, MaxEntries) {
			return ErrWide
		}
		sort.Strings(names)
		for _, name := range names {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			path := filepath.Join(dir, name)
			if !allowed(name) || name == "vendor" || name == "node_modules" || len(path) > 512 {
				s.Excluded++
				continue
			}
			fi, e := root.Lstat(path)
			if e != nil {
				return ErrScope
			}
			if fi.IsDir() {
				if e = walk(path, depth+1); e != nil {
					return e
				}
				continue
			}
			if !strings.HasSuffix(name, ".go") || !Single(fi) || fi.Size() > MaxFile {
				s.Excluded++
				continue
			}
			id := identity(fi)
			s.Items = append(s.Items, Entry{Path: path, Size: fi.Size(), identity: id})
		}
		return nil
	}
	if limit <= 0 {
		return nil, ErrWide
	}
	if e = walk(".", 0); e != nil {
		return nil, e
	}
	sort.Slice(s.Items, func(i, j int) bool { return s.Items[i].Path < s.Items[j].Path })
	for _, f := range s.Items {
		fmt.Fprintf(scopeHash, "%s\x00%s\x00", f.Path, f.identity)
	}
	s.Key = hex.EncodeToString(scopeHash.Sum(nil))
	for i := range s.Items {
		s.Items[i].ID = Hash([]byte(s.Key + "\x00" + s.Items[i].Path))[:32]
	}
	ok = true
	return s, nil
}

// Walk each component relative to an open directory descriptor. A directory
// swapped for a link after discovery must not redirect even an intermediate open.
func (s *Scope) Read(id string) ([]byte, error) {
	for _, item := range s.Items {
		if item.ID != id {
			continue
		}
		f, e := s.root.Open(".")
		if e != nil {
			return nil, ErrScope
		}
		parts := strings.Split(item.Path, "/")
		for i, name := range parts {
			flags := syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
			if i+1 < len(parts) {
				flags |= syscall.O_DIRECTORY
			}
			fd, err := syscall.Openat(int(f.Fd()), name, flags, 0)
			f.Close()
			if err != nil {
				return nil, ErrScope
			}
			f = os.NewFile(uintptr(fd), "source")
		}
		defer f.Close()
		same := func() bool { fi, e := f.Stat(); return e == nil && Single(fi) && identity(fi) == item.identity }
		if !same() {
			return nil, ErrScope
		}
		b, e := io.ReadAll(io.LimitReader(f, MaxFile+1))
		if e != nil || int64(len(b)) != item.Size || !same() || !utf8.Valid(b) || bytes.IndexByte(b, 0) != -1 {
			return nil, ErrScope
		}
		return b, nil
	}
	return nil, ErrScope
}

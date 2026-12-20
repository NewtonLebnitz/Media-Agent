package picore

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type backup struct {
	Reversing            bool `json:",omitempty"`
	Project, Session, ID string
	Before, After        files
	Created              []string
}

func (w *Workspace) matching() bool {
	return w.selected != nil && w.reviewed == fingerprint([]files{w.Base, w.View, w.selected})
}
func (w *Workspace) apply() (string, error) {
	if w.launch.noSession {
		return "", errors.New("apply requires a saved session")
	}
	if !w.matching() {
		return "", errors.New("review the current /diff or /select first")
	}
	if cmd := w.pendingBuild(fingerprint(w.selected)); cmd != "" {
		return "", fmt.Errorf("retry the unresolved build before applying: %s", cmd)
	}
	if w.Test != "" && w.Tested != fingerprint(w.selected) {
		return "", errors.New("run /test on this selection and pass before applying")
	}
	if e := protect(w.Base, w.selected); e != nil {
		return "", e
	}
	if e := w.selected.validate(); e != nil {
		return "", e
	}
	// Validate the selected combination, even where no test runner is available.
	for _, name := range changes(w.Base, w.selected) {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".go":
			if _, e := parser.ParseFile(token.NewFileSet(), name, w.selected[name], parser.SkipObjectResolution); e != nil {
				return "", fmt.Errorf("invalid selected Go file: %w", e)
			}
		case ".json":
			if !json.Valid([]byte(w.selected[name])) {
				return "", fmt.Errorf("invalid selected JSON: %s", name)
			}
		}
	}
	var gaps GoOmissions
	current, _, e := scanSnapshot(w.dir, &gaps)
	if e != nil || fingerprint(current) != fingerprint(w.Base) {
		return "", conflict
	}
	if w.requiresInventory(w.selected) {
		if msg := w.Omissions.notice(); msg != "" {
			return "", errors.New(msg)
		}
		if msg := gaps.notice(); msg != "" {
			return "", errors.New(msg)
		}
	}
	b := backup{Project: w.dir, Session: w.ID, ID: nonce(), Before: files{}, After: files{}}
	for _, name := range changes(w.Base, w.selected) {
		if v, ok := w.Base[name]; ok {
			b.Before[name] = v
		} else {
			b.Created = append(b.Created, name)
		}
		b.After[name] = w.selected[name]
	}
	if len(b.After) == 0 {
		return "", errors.New("nothing selected")
	}
	path := filepath.Join(w.folder, "backup-"+b.ID+".json")
	if e = persist(path, b); e != nil {
		return "", e
	}
	var check backup
	if e = loadState(path, &check); e != nil || fingerprint(check) != fingerprint(b) {
		return "", errors.New("backup did not verify")
	}
	if e = w.install(b); e != nil {
		return "", fmt.Errorf("%w; inspect backup %s before proceeding", e, path)
	}
	w.LastApply, w.BackupDigest = b.ID, fingerprint(b)
	w.previewUndo = ""
	w.Base = w.selected
	w.NeedsNewTest = false
	w.NeedsReplay = false
	w.StartDelta, w.StartDigest, w.ObservedRed = nil, "", nil
	w.currentPass = ""
	w.clearSelection()
	if e = w.save(); e != nil {
		return "", fmt.Errorf("applied but session save failed; inspect %s", path)
	}
	return "Applied and read back. Backup: " + path, nil
}
func (w *Workspace) install(b backup) error {
	root, e := os.OpenRoot(w.dir)
	if e != nil {
		return e
	}
	defer root.Close()
	journal := filepath.Join(w.folder, "applying.json")
	if _, e = os.Lstat(journal); !os.IsNotExist(e) {
		return errors.New("unfinished application; inspect /recovery")
	}
	for _, n := range b.After.sorted() {
		old, ok, e := original(root, n)
		if e != nil || ok == slices.Contains(b.Created, n) || old != b.Before[n] {
			return conflict
		}
	}
	if e = persist(journal, b); e != nil {
		return e
	}
	for _, n := range b.After.sorted() {
		if e = installOne(root, n, b); e != nil {
			return e
		}
	}
	return os.Remove(journal)
}

// Write a sibling first. Never truncate the user's existing file.
func installOne(root *os.Root, n string, b backup) error {
	p := filepath.FromSlash(n)
	if e := root.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	tmp := filepath.Join(filepath.Dir(p), ".media-code-"+nonce())
	mode := os.FileMode(0600)
	created := slices.Contains(b.Created, n)
	if !created {
		info, e := root.Lstat(p)
		if e != nil || !info.Mode().IsRegular() {
			return conflict
		}
		mode = info.Mode().Perm()
	}
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	if _, e = f.WriteString(b.After[n]); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	old, ok, e := original(root, n)
	if e != nil || ok == created || old != b.Before[n] {
		return conflict
	}
	if created {
		// An exclusive create also works on exFAT, which lacks hard links.
		dst, e := root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if e != nil {
			return e
		}
		if _, e = dst.WriteString(b.After[n]); e == nil {
			e = dst.Sync()
		}
		ce = dst.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
	} else if e = root.Rename(tmp, p); e != nil {
		return e
	}
	actual, ok, e := original(root, n)
	if e != nil || !ok || actual != b.After[n] {
		return errors.New("readback failed")
	}
	return nil
}
func (w *Workspace) recovery() (string, error) {
	p := filepath.Join(w.folder, "applying.json")
	var b backup
	if e := loadState(p, &b); e != nil {
		return "", e
	}
	if b.Project != w.dir {
		return "", errScope
	}
	r, e := os.OpenRoot(w.dir)
	if e != nil {
		return "", e
	}
	defer r.Close()
	out := "Pending application " + b.ID + " (no automatic retry)\n"
	if b.Reversing {
		out += "Rollback in progress. Written means still applied. Original means restored.\n"
	}
	for _, n := range b.After.sorted() {
		value, ok, e := original(r, n)
		flag := "outside expected versions"
		if e == nil && ok && value == b.After[n] {
			flag = "written"
		} else if e == nil && ok != slices.Contains(b.Created, n) && value == b.Before[n] {
			flag = "original"
		}
		out += flag + "  " + n + "\n"
	}
	return out + "Inspect " + p + " and the corresponding backup before moving the journal aside.", nil
}

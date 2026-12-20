package picore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Roll back only the last verified application from this session. Preserve
// untouched candidates. An explicit preview binds both the source and copy.
func (w *Workspace) rollback(id string) (string, error) {
	seal := w.previewUndo
	w.previewUndo = ""
	if len(w.LastApply) != 24 || strings.Trim(w.LastApply, "0123456789abcdef") != "" {
		return "", errors.New("no verified application in this session")
	}
	var b backup
	path := filepath.Join(w.folder, "backup-"+w.LastApply+".json")
	if loadState(path, &b) != nil || b.Project != w.dir || b.Session != w.ID || b.ID != w.LastApply || fingerprint(b) != w.BackupDigest || b.Reversing || b.Before.validate() != nil || b.After.validate() != nil || len(b.After) == 0 {
		return "", errors.New("backup could not be verified")
	}
	if err := w.verifySource(new(GoOmissions)); err != nil {
		return "", err
	}
	current := w.Base
	base, view := w.Base.clone(), w.View.clone()
	var review strings.Builder
	for _, n := range b.After.sorted() {
		if !equalAt(current, b.After, n) || !equalAt(view, b.After, n) {
			return "", conflict
		}
		old, ok := b.Before[n]
		if ok == slices.Contains(b.Created, n) {
			return "", conflict
		}
		if ok {
			base[n] = old
			view[n] = old
			fmt.Fprintln(&review, "Restore", n)
		} else {
			delete(base, n)
			delete(view, n)
			fmt.Fprintln(&review, "Remove file created by this application", n)
		}
	}
	if base.validate() != nil || view.validate() != nil {
		return "", conflict
	}
	want := fingerprint([]string{w.ID, w.BackupDigest, w.version(w.Base), w.version(w.View)})
	if id == "" {
		w.previewUndo = want
		return review.String() + "Both versions remain in the backup. Confirm with /rollback " + b.ID, nil
	}
	if id != b.ID || seal != want {
		return "", errors.New("review /rollback first")
	}
	r, e := os.OpenRoot(w.dir)
	if e != nil {
		return "", e
	}
	defer r.Close()
	journal := filepath.Join(w.folder, "applying.json")
	if _, e = os.Lstat(journal); !os.IsNotExist(e) {
		return "", errors.New("unfinished application. Inspect /recovery")
	}
	b.Reversing = true
	if e = persist(journal, b); e != nil {
		return "", e
	}
	reverse := backup{Before: b.After, After: b.Before}
	for _, n := range b.After.sorted() {
		if slices.Contains(b.Created, n) {
			if v, ok, e := original(r, n); e != nil || !ok || v != b.After[n] {
				return "", conflict
			}
			e = r.Remove(filepath.FromSlash(n))
		} else {
			e = installOne(r, n, reverse)
		}
		if e != nil {
			return "", e
		}
		v, ok, e := original(r, n)
		if e != nil || ok == slices.Contains(b.Created, n) || v != b.Before[n] {
			return "", errors.New("rollback readback failed. Inspect /recovery")
		}
	}
	if w.index != nil {
		if err := w.refreshIndex(b.After, b.Before); err != nil {
			return "", err
		}
	} else {
		actual, _, e := snapshot(w.dir)
		if e != nil || fingerprint(actual) != fingerprint(base) {
			return "", conflict
		}
	}
	w.Base, w.View = base, view
	w.StartDelta, w.StartDigest, w.ObservedRed = nil, "", nil
	w.LastApply, w.BackupDigest, w.Tested = "", "", ""
	w.SourceChanged = true
	w.seen = map[string]string{}
	w.clearSelection()
	if e = w.save(); e != nil {
		return "", e
	}
	if e = os.Remove(journal); e != nil {
		return "", e
	}
	return "Restored and read back. Both versions retained in " + path, nil
}

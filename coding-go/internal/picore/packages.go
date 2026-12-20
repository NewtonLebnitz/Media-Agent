package picore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Resolve only local data packages under the trusted .pi directory. Validate
// every parent before allowing the resource walker to open a directory.
func localPackages(r *os.Root) ([]string, int, error) {
	body, ok, e := readProjectFile(r, ".pi/settings.json", 64<<10, true)
	if e != nil || !ok {
		return nil, 0, e
	}
	var cfg struct{ Packages []json.RawMessage }
	if json.Unmarshal([]byte(body), &cfg) != nil || len(cfg.Packages) > 32 {
		return nil, 0, errScope
	}
	var paths []string
	skipped := 0
	for _, entry := range cfg.Packages {
		var name string
		if json.Unmarshal(entry, &name) != nil || !strings.HasPrefix(name, "./") {
			skipped++
			continue
		}
		name = strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
		if !pathOK(name+".txt") || strings.Count(name, "/") > 4 {
			return nil, 0, errScope
		}
		base := ".pi"
		for _, part := range strings.Split(name, "/") {
			if !component(part) {
				return nil, 0, errScope
			}
			base += "/" + part
			fi, e := r.Lstat(filepath.FromSlash(base))
			if e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				return nil, 0, errors.New("unsafe or missing local package directory")
			}
		}
		// Refuse selective or nonstandard manifests rather than loading content
		// that the author explicitly left out of the declared package.
		manifest, has, e := readProjectFile(r, base+"/package.json", 64<<10, true)
		if e != nil {
			return nil, 0, e
		}
		if has {
			var pack struct{ Pi json.RawMessage }
			if json.Unmarshal([]byte(manifest), &pack) != nil {
				return nil, 0, errScope
			}
			if len(pack.Pi) > 0 {
				skipped++
				continue
			}
		}
		paths = append(paths, base)
	}
	return paths, skipped, nil
}
func (c catalog) packageList() string {
	var b strings.Builder
	for _, n := range c.Packages {
		fmt.Fprintf(&b, "\nLocal data package · %s", n)
	}
	if c.Skipped > 0 {
		fmt.Fprintf(&b, "\n%d unsupported package declarations skipped. No code was installed.", c.Skipped)
	}
	return b.String()
}
func editorBindings(r *os.Root) (map[string]string, error) {
	raw, ok, e := readProjectFile(r, ".pi/keybindings.json", 32<<10, true)
	if e != nil || !ok {
		return nil, e
	}
	actions := map[string]string{
		"cursorUp": "up", "cursorDown": "down", "cursorLeft": "left", "cursorRight": "right", "cursorWordLeft": "word-left", "cursorWordRight": "word-right", "cursorLineStart": "home", "cursorLineEnd": "end", "deleteCharBackward": "del", "deleteCharForward": "delete", "deleteWordBackward": "kill-left", "deleteWordForward": "kill-right", "deleteToLineStart": "clear", "deleteToLineEnd": "kill-end", "yank": "yank", "yankPop": "yank-pop", "undo": "undo", "historyPrevious": "prev", "historyNext": "next", "pageUp": "page-up", "pageDown": "page-down", "jumpForward": "jump", "jumpBackward": "jump-back"}
	var cfg map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return nil, errScope
	}
	keys := map[string]string{}
	for name, value := range cfg {
		action := actions[strings.TrimPrefix(name, "tui.editor.")]
		if action == "" || !strings.HasPrefix(name, "tui.editor.") {
			continue
		}
		var names []string
		if json.Unmarshal(value, &names) != nil {
			var key string
			if json.Unmarshal(value, &key) != nil {
				return nil, errScope
			}
			names = []string{key}
		}
		for _, k := range names {
			if len(k) != 5 || k[:4] != "alt+" || k[4] < 'a' || k[4] > 'z' {
				continue
			}
			if keys[k] != "" {
				return nil, errors.New("duplicate editor binding")
			}
			keys[k] = action
		}
	}
	return keys, nil
}

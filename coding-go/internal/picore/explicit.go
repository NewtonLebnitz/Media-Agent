package picore

import (
	"errors"
	"flag"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type explicitResource struct{ kind, name string }

func (o *launchOptions) addFlags(f *flag.FlagSet) {
	f.StringVar(&o.cwd, "cwd", "", "open a specific project directory")
	f.StringVar(&o.tui, "tui-mode", "fullscreen", "fullscreen or regular")
	f.StringVar(&o.theme, "use-theme", "", "select a theme for this run")
	f.StringVar(&o.sessionID, "session-id", "", "open or create a project session by native ID")
	f.BoolVar(&o.noThemes, "no-themes", false, "skip discovered palettes")
	f.BoolVar(&o.verbose, "verbose", false, "show active settings at startup")
	f.BoolVar(&o.offline, "offline", false, "no remote provider or sharing calls")
	for _, kind := range []string{"skill", "prompt-template", "theme"} {
		f.Func(kind, "explicit local "+kind+" file relative to the project", func(name string) error {
			if len(o.files) >= 32 {
				return errScope
			}
			name = strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "./")
			if !pathOK(strings.TrimPrefix(strings.TrimPrefix(name, ".pi/"), ".agents/")) {
				return errScope
			}
			if kind == "theme" && path.Ext(name) != ".json" || kind != "theme" && path.Ext(name) != ".md" {
				return errScope
			}
			o.files = append(o.files, explicitResource{kind, name})
			return nil
		})
	}
}

// Explicit local resources do not opt the rest of the project into discovery.
func (w *Workspace) withExplicit(c catalog) (catalog, error) {
	c = w.launch.filter(c)
	if w.launch.noThemes {
		c.Themes = nil
	}
	if len(w.launch.files) == 0 {
		return c, nil
	}
	dir, e := os.OpenRoot(w.dir)
	if e != nil {
		return c, e
	}
	defer dir.Close()
	if c.Themes == nil {
		c.Themes = map[string]palette{}
	}
	if c.Readable == nil {
		c.Readable = files{}
	}
	total := 0
	for _, file := range w.launch.files {
		body, ok, e := readProjectFile(dir, file.name, 64<<10, true)
		total += len(body)
		if e != nil || !ok || total > 256<<10 {
			return c, errors.New("invalid explicit resource")
		}
		if file.kind == "theme" {
			name := strings.TrimSuffix(path.Base(file.name), ".json")
			if !safeTitle.MatchString(name) || name == "plain" || name == "dark" || name == "light" || name == "system" {
				return c, errScope
			}
			colors, e := parsePalette(body)
			if e != nil {
				return c, e
			}
			c.Themes[name] = colors
			continue
		}
		skill := file.kind == "skill"
		x, e := markdownResource(file.name, body, skill)
		if e != nil {
			return c, e
		}
		group := &c.Templates
		if skill {
			group = &c.Skills
		}
		exists := false
		for _, other := range *group {
			if x.Name == other.Name {
				if x.Path != other.Path {
					return c, errScope
				}
				exists = true
			}
		}
		if !exists {
			*group = append(*group, x)
		}
		if skill && !x.Explicit {
			c.Readable[x.Path] = x.Body
		}
	}
	c.trusted = true
	return c, nil
}
func (w *Workspace) launchSession(id string, once bool) error {
	if w.launch.sessionID != "" {
		if id != "" || once || w.launch.noSession || !validID(w.launch.sessionID) {
			return errScope
		}
		_, err := os.Lstat(filepath.Join(w.folder, w.launch.sessionID+".json"))
		if err == nil {
			id = w.launch.sessionID
		} else if !os.IsNotExist(err) {
			return err
		} else {
			w.initialID = w.launch.sessionID
		}
	}
	defer func() { w.initialID = "" }()
	if e := w.start(id, once); e != nil {
		return e
	}
	if theme := w.launch.theme; theme != "" {
		for _, name := range w.themeNames() {
			if theme == name {
				w.runTheme = theme
				return nil
			}
		}
		return errors.New("unknown theme, use --theme with a local palette file or enable project trust")
	}
	return nil
}
func (w *Workspace) themeName() string {
	if w.runTheme != "" {
		return w.runTheme
	}
	return w.options.Theme
}

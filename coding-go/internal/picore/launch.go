package picore

import (
	"errors"
	"flag"
	"io"
	"strings"
)

// These choices belong to this invocation, not project preferences.
type launchOptions struct {
	files                                                                     []explicitResource
	cwd, tui, theme, sessionID                                                string
	noThemes, verbose, offline                                                bool
	noSession, noContext, noSkills, noTemplates, noExtensions, version, stdin bool
	fork, export, provider, models, system, appendSystem                      string
}

func (o *launchOptions) flags(f *flag.FlagSet) {
	o.addFlags(f)
	f.BoolVar(&o.version, "version", false, "show the installed version")
	f.BoolVar(&o.version, "v", false, "show the installed version")
	f.BoolVar(&o.stdin, "stdin", false, "prepend piped text to a JSON prompt")
	f.BoolVar(&o.noSession, "no-session", false, "keep this new session in memory only, without apply or resume")
	f.BoolVar(&o.noContext, "no-context-files", false, "omit project instructions")
	f.BoolVar(&o.noSkills, "no-skills", false, "disable skills")
	f.BoolVar(&o.noTemplates, "no-prompt-templates", false, "disable prompt templates")
	f.BoolVar(&o.noExtensions, "no-extensions", false, "disable extension loading")
	f.StringVar(&o.fork, "fork", "", "copy an existing project session into a new one")
	f.StringVar(&o.export, "export", "", "export a project session ID to a new HTML file")
	f.StringVar(&o.provider, "provider", "deepseek", "configured provider")
	f.StringVar(&o.models, "models", "", "comma-separated model cycle for this invocation")
	f.StringVar(&o.system, "system-prompt", "", "task guidance, given as text")
	f.StringVar(&o.appendSystem, "append-system-prompt", "", "extra system guidance, given as text")
}
func (o launchOptions) validate() error {
	if o.provider != "deepseek" || len(o.system)+len(o.appendSystem) > 32<<10 || !textOK(o.system) || !textOK(o.appendSystem) {
		return errScope
	}
	if o.models != "" {
		var w Workspace
		if _, err := w.modelScope(o.models); err != nil {
			return err
		}
	}
	return nil
}
func (o launchOptions) filter(c catalog) catalog {
	if o.noSkills {
		c.Skills = nil
		c.Readable = nil
	}
	if o.noTemplates {
		c.Templates = nil
	}
	if o.noContext {
		c.Instructions = nil
	}
	return c
}
func (o launchOptions) prompt(arg string, in io.Reader) (string, error) {
	if !o.stdin {
		return arg, nil
	}
	b, e := io.ReadAll(io.LimitReader(in, promptLimit+1))
	if e != nil || len(b) > promptLimit {
		return "", errScope
	}
	s := strings.TrimRight(string(b), "\r\n")
	if arg != "" {
		s += "\n\n" + arg
	}
	if userMessage(s) != nil || strings.HasPrefix(strings.TrimSpace(s), "/") || strings.HasPrefix(strings.TrimSpace(s), "!") {
		return "", errors.New("expected plain prompt data on stdin")
	}
	return s, nil
}
func (w *Workspace) guidance() string {
	var b strings.Builder
	if w.launch.system != "" {
		b.WriteString("\nTask guidance:\n" + w.launch.system)
	}
	if w.launch.appendSystem != "" {
		b.WriteString("\nAdditional guidance:\n" + w.launch.appendSystem)
	}
	return b.String()
}

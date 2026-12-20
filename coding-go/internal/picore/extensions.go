package picore

import (
	"context"
	"errors"
	"os"
	"strings"

	"golang.org/x/term"
)

// Command is registered only by a trusted embedding program. It never becomes
// a model tool. An optional list of choices opens the same picker as /theme.
type Command struct {
	Name, Description string
	Choices           []string
	Run               func(context.Context, string) (Panel, error)
}
type Panel struct {
	Message, Status, Draft string
	Widget                 []string
}

func (w *Workspace) registerCommands(commands []Command) error {
	if len(commands) > 48 {
		return errScope
	}
	seen := map[string]bool{}
	for _, c := range commands {
		if !safeTitle.MatchString(c.Name) || reserved(c.Name) || seen[c.Name] || len(c.Description) > 256 || !textOK(c.Description) || c.Run == nil || len(c.Choices) > 64 {
			return errScope
		}
		if _, ok := w.extension(c.Name); ok {
			return errScope
		}
		if _, ok := w.projectCommand("/" + c.Name); ok {
			return errScope
		}
		seen[c.Name] = true
		for _, s := range c.Choices {
			if len(s) > 100 || s == "" || strings.TrimSpace(s) != s || strings.ContainsAny(s, "\r\n\t") || !textOK(s) {
				return errScope
			}
		}
		c.Choices = append([]string(nil), c.Choices...)
		w.userCommands = append(w.userCommands, c)
	}
	return nil
}
func (w *Workspace) command(name string) (Command, bool) {
	for _, c := range w.userCommands {
		if name == "/"+c.Name {
			return c, true
		}
	}
	return Command{}, false
}
func (w *Workspace) runCommand(ctx context.Context, c Command, arg string) (string, error) {
	if _, ok := w.projectCommand("/" + c.Name); ok {
		return "", errors.New("project command conflicts with a host command")
	}
	if len(arg) > 4096 || !textOK(arg) {
		return "", errScope
	}
	if len(c.Choices) > 0 {
		found := false
		for _, v := range c.Choices {
			if v == arg {
				found = true
			}
		}
		if !found {
			return "", errors.New("choose one of " + strings.Join(c.Choices, ", "))
		}
	}
	panel, err := c.Run(ctx, arg)
	if err != nil {
		return "", errors.New("extension command failed")
	}
	if len(panel.Message) > 32<<10 || len(panel.Widget) > 4 || len(panel.Status) > 96 || !textOK(panel.Status) || !textOK(panel.Message) || strings.ContainsAny(panel.Status, "\r\n\t") {
		return "", errScope
	}
	if panel.Draft != "" && (userMessage(panel.Draft) != nil || !w.editableInput(panel.Draft)) {
		return "", errScope
	}
	for _, line := range panel.Widget {
		if len(line) > 256 || !textOK(line) || strings.ContainsAny(line, "\n\r") {
			return "", errScope
		}
	}
	panel.Widget = append([]string(nil), panel.Widget...)
	w.draft = panel.Draft
	w.panel = panel
	w.event("extension_ui_request", record{"method": "setStatus", "key": c.Name, "text": panel.Status})
	w.event("extension_ui_request", record{"method": "setWidget", "key": c.Name, "lines": panel.Widget})
	return panel.Message, nil
}
func (w *Workspace) extensionHelp() string {
	var b strings.Builder
	for _, c := range w.userCommands {
		b.WriteString("\n/" + c.Name + "   " + c.Description)
	}
	return b.String()
}

// Interactive uses the host's provider, registered extensions and event sink.
// It requires an actual terminal. Query and Prompt remain available separately.
func (a *Agent) Interactive(ctx context.Context) error {
	if !a.mu.TryLock() {
		return errors.New("agent busy")
	}
	defer a.mu.Unlock()
	if a.w == nil || !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return errors.New("interactive terminal required")
	}
	return console(ctx, a.w, a.fn, true, "")
}

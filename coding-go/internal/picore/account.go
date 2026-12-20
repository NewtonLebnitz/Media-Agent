package picore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const releaseVersion = "0.8.0-rc.3"

type desk struct {
	capture        string
	secret, github []byte
	invalid        bool
	preview        sharePreview
	logoutCode     string
	managed        bool
}

func keyBytes(b []byte) bool {
	if len(b) < 12 || len(b) > 256 {
		return false
	}
	for _, c := range b {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}
func (d *desk) reset() {
	clear(d.secret)
	d.capture = ""
	d.secret = nil
	d.invalid = false
}
func (d *desk) close()                  { d.reset(); clear(d.github); d.github = nil }
func (w *Workspace) managedKey() string { return filepath.Join(w.folder, "deepseek.dpapi") }

// Raw terminal input is already owned by the editor goroutine. Never send
// credentials through the editor buffer, command history, events or transcript.
func (d *desk) input(w *Workspace, ev input, provider *Provider) string {
	if ev.cancel {
		d.reset()
		return "Login cancelled."
	}
	switch ev.key {
	case "add":
		if len(d.secret)+len(ev.text) > 256 || strings.ContainsAny(ev.text, "\r\n") {
			d.invalid = true
			return ""
		}
		d.secret = append(d.secret, ev.text...)
	case "del":
		if n := len(d.secret); n > 0 {
			d.secret[n-1] = 0
			d.secret = d.secret[:n-1]
		}
	case "submit":
		defer d.reset()
		if d.invalid || !keyBytes(d.secret) {
			return "Invalid input. Login cancelled."
		}
		if d.capture == "github" {
			if !strings.HasPrefix(string(d.secret), "ghp_") && !strings.HasPrefix(string(d.secret), "github_pat_") {
				return "Expected a GitHub Gist token."
			}
			clear(d.github)
			d.github = append([]byte(nil), d.secret...)
			return "GitHub Gist token ready for this process only. Nothing sent."
		}
		if !strings.HasPrefix(string(d.secret), "sk-") {
			return "Expected a DeepSeek key."
		}
		note := "DeepSeek ready for this process only."
		if d.capture == "save" {
			if err := storeKey(w.managedKey(), d.secret); err != nil {
				return "Key not saved. Existing records are never overwritten."
			}
			note = "Saved a project-specific Windows encrypted key."
			d.managed = true
		}
		*provider = liveProvider(string(d.secret))
		return note + " No network request made."
	case "clear":
		clear(d.secret)
		d.secret = d.secret[:0]
	default:
		d.invalid = true
	}
	return ""
}
func (d *desk) action(ctx context.Context, w *Workspace, line string, provider *Provider) (string, error) {
	if w.launch.offline && (strings.HasPrefix(strings.TrimSpace(line), "/login") || strings.HasPrefix(strings.TrimSpace(line), "/share")) {
		return "", errors.New("disabled by --offline")
	}
	cmd, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "/copy":
		if arg != "" {
			return "", errScope
		}
		text, e := w.navigate("/copy", "", false)
		if e != nil {
			return "", e
		}
		return copyAnswer(text, systemCopy)
	case "/bug":
		return issueLink(arg)
	case "/share":
		if arg == "" {
			return w.prepareShare(&d.preview)
		}
		if !w.online {
			return "", errors.New("sharing requires --live")
		}
		return w.publishShare(ctx, &d.preview, arg, d.github, nil)
	case "/login":
		if !w.online {
			return "", errors.New("offline. Restart with --live to configure authentication")
		}
		if arg == "" {
			return fmt.Sprintf("DeepSeek active: %t · Gist token: %t. /login deepseek (memory), /login deepseek save (Windows project key), /login github (Gist only). Never put keys in commands.", *provider != nil, len(d.github) > 0), nil
		}
		switch arg {
		case "deepseek", "github":
			d.capture = arg
		case "deepseek save":
			if runtime.GOOS != "windows" {
				return "", errors.New("only Windows supports saved DPAPI credentials")
			}
			if _, e := os.Lstat(w.managedKey()); !os.IsNotExist(e) {
				return "", errors.New("managed key already present or unavailable")
			}
			d.capture = "save"
		default:
			return "", errors.New("use /login deepseek or /login github without a key argument")
		}
		d.secret = make([]byte, 0, 256)
		return "Enter credential privately. Enter submits. Esc cancels.", nil
	case "/logout":
		if arg == "github" {
			clear(d.github)
			d.github = nil
			d.preview = sharePreview{}
			return "Gist token cleared.", nil
		}
		if !w.online {
			return "", errScope
		}
		if arg != "" && arg != "deepseek" && !(d.logoutCode != "" && arg == "deepseek "+d.logoutCode) {
			return "", errScope
		}
		if d.managed {
			if arg == "" || arg == "deepseek" {
				d.logoutCode = nonce()[:12]
				return "To remove the project key, enter /logout deepseek " + d.logoutCode + ". Explicit --key-file credentials are never removed.", nil
			}
			d.logoutCode = ""
			if e := os.Remove(w.managedKey()); e != nil {
				return "", errors.New("managed key could not be removed")
			}
			d.managed = false
		}
		*provider = nil
		return "DeepSeek disconnected. External key files unchanged.", nil
	}
	return "", errScope
}
func copyAnswer(text string, write func(string) error) (string, error) {
	if !textOK(text) || len(text) > 1<<20 {
		return "", errScope
	}
	if write(text) != nil {
		return "Clipboard unavailable. Last answer:\n" + text, nil
	}
	return "Last answer sent to clipboard.", nil
}

func deskCommand(s string) bool {
	name, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	switch name {
	case "/copy", "/login", "/logout", "/share", "/bug":
		return true
	}
	return false
}

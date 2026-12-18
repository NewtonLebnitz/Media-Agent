package picore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Compose a link only. Never copy the conversation, environment or local paths
// into the issue. The user decides whether to submit it on GitHub.
func issueLink(note string) (string, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return "Describe the problem with /bug DESCRIPTION. Only the description and runtime version go into the draft URL. Review it before submitting.", nil
	}
	if len(note) > 480 || !textOK(note) || strings.ContainsAny(note, "\r\n") {
		return "", errScope
	}
	q := url.Values{}
	q.Set("title", "Coding terminal: "+short(note, 70))
	q.Set("body", note+"\n\nMedia Agent "+releaseVersion+" · "+runtime.GOOS+"/"+runtime.GOARCH+"\n\nSteps to reproduce:\n\nExpected:\n\nActual:\n")
	return "Draft only. Review and submit manually:\nhttps://github.com/NewtonLebnitz/Media-Agent/issues/new?" + q.Encode(), nil
}

type sharePreview struct{ code, digest, id string }

func (w *Workspace) prepareShare(p *sharePreview) (string, error) {
	*p = sharePreview{}
	if w.Pending || w.Unknown > 0 {
		return "", errScope
	}
	found := false
	for _, m := range w.History {
		if !visibleText(m) {
			continue
		}
		if !textOK(m.Content) {
			return "", errScope
		}
		found = true
	}
	if !found || !validName(w.Name) {
		return "", errors.New("no shareable conversation")
	}
	data, e := w.transcript()
	if e != nil || len(data) > 900<<10 {
		return "", errors.New("conversation too large to share")
	}
	path, e := w.newExport("review-"+nonce()+".html", data)
	if e != nil {
		return "", e
	}
	*p = sharePreview{nonce()[:12], hash(data), w.ID}
	return fmt.Sprintf("Review the full HTML including attachments first: %s\n%d bytes · SHA256 %s\nAnyone with the secret Gist link can read it. Requires --live and /login github. To upload once, enter /share confirm %s", path, len(data), p.digest, p.code), nil
}

var gistLink = regexp.MustCompile(`^https://gist\.github\.com/(?:[a-zA-Z0-9-]+/)?[a-f0-9]{5,64}$`)

func (w *Workspace) publishShare(ctx context.Context, p *sharePreview, confirmation string, token []byte, transport http.RoundTripper) (string, error) {
	old := *p
	*p = sharePreview{}
	if old.code == "" || confirmation != "confirm "+old.code || old.id != w.ID || w.Pending || w.Unknown > 0 || !keyBytes(token) {
		return "", errors.New("share not authorized. Check /login github and create a fresh preview")
	}
	data, e := w.transcript()
	if e != nil || old.digest != hash(data) || bytes.Contains(data, token) {
		return "", errors.New("conversation changed. Review again")
	}
	payload, e := json.Marshal(record{"public": false, "description": "Media Agent conversation", "files": record{"session.html": record{"content": string(data)}}})
	if e != nil {
		return "", errScope
	}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	req, e := http.NewRequestWithContext(ctx, "POST", "https://api.github.com/gists", bytes.NewReader(payload))
	if e != nil {
		return "", errScope
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+string(token))
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	result, e := client.Do(req)
	unknown := errors.New("upload status unknown. Check your Gists before trying again")
	if e != nil {
		return "", unknown
	}
	defer result.Body.Close()
	if result.StatusCode != 201 {
		return "", fmt.Errorf("Gist HTTP %d. Check your Gists before trying again", result.StatusCode)
	}
	var receipt struct {
		URL    string `json:"html_url"`
		Public *bool  `json:"public"`
	}
	if json.NewDecoder(io.LimitReader(result.Body, 4<<20)).Decode(&receipt) != nil || receipt.Public == nil || *receipt.Public || !gistLink.MatchString(receipt.URL) {
		return "", unknown
	}
	return "Shared HTML as an unlisted Gist: " + receipt.URL, nil
}

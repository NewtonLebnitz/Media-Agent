package picore

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeWire func(*http.Request) (*http.Response, error)

func (f fakeWire) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProviderOffline(t *testing.T) {
	const marker = "offline-only-marker"
	for _, kind := range []string{"ok", "reflected", "redirect", "truncated", "rejected"} {
		t.Run(kind, func(t *testing.T) {
			w, _, _ := fixture(t)
			w.stream = true
			hits := 0
			var shown strings.Builder
			transport := fakeWire(func(r *http.Request) (*http.Response, error) {
				hits++
				if hits > 1 || r.Method != "POST" || r.URL.String() != endpoint || r.Header.Get("Authorization") != "Bearer "+marker {
					t.Fatal("unexpected request")
				}
				b, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err != nil || !json.Valid(b) || strings.Contains(string(b), marker) || !strings.Contains(string(b), model) {
					t.Fatal("unexpected body")
				}
				first, second := "he", "llo"
				if kind == "reflected" {
					first = marker[:8]
					second = marker[8:]
				}
				body := "data: " + `{"choices":[{"delta":{"content":"` + first + `"}}]}` + "\n" +
					"data: " + `{"choices":[{"delta":{"content":"` + second + `"},"finish_reason":"stop"}]}` + "\n" +
					"data: " + `{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":3}}` + "\n"
				if kind != "truncated" {
					body += "data: [DONE]\n"
				}
				res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
				res.Header.Set("Content-Type", "text/event-stream")
				if kind == "redirect" {
					res.StatusCode = 307
					res.Header.Set("Location", "https://example.invalid/no")
				}
				if kind == "rejected" {
					res.StatusCode = 429
				}
				return res, nil
			})
			run := turn{w, Permit{}, httpProvider(marker, transport), func(s string) { shown.WriteString(s) }, nil}
			err := run.run(context.Background(), "Explain this project")
			if hits != 1 || (err == nil) != (kind == "ok") || len(changes(w.Base, w.View)) != 0 {
				t.Fatal(err, hits)
			}
			if kind == "ok" && (shown.String() != "hello" || w.Input != 9 || w.Output != 3) {
				t.Fatal("incomplete reply")
			}
			raw, _ := json.Marshal(w.Session)
			if strings.Contains(shown.String()+string(raw), marker) {
				t.Fatal("reflected credential")
			}
		})
	}
}

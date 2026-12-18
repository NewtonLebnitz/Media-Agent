package picore

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const offlineKey = "offline-transport-marker"
const okReply = `{"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"done"}}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`

// Dial only the in-process TLS fixture, even though the request still uses
// the production host and path. Trust only the test certificate.
func localWire(t *testing.T, handler http.HandlerFunc, fail func(int32) error) (*http.Transport, *atomic.Int32) {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	var dials atomic.Int32
	tr := modelTransport(func(ctx context.Context, network, addr string) (net.Conn, error) {
		n := dials.Add(1)
		if fail != nil {
			if e := fail(n); e != nil {
				return nil, e
			}
		}
		return (&net.Dialer{Timeout: time.Second * 3}).DialContext(ctx, "tcp", s.Listener.Addr().String())
	})
	tr.TLSClientConfig.RootCAs = s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tr.TLSClientConfig.ServerName = "example.com"
	t.Cleanup(tr.CloseIdleConnections)
	return tr, &dials
}
func success(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, okReply)
}
func TestTransportReuse(t *testing.T) {
	for _, cold := range []bool{true, false} {
		t.Run(fmt.Sprintf("disable-keepalive=%t", cold), func(t *testing.T) {
			var posts atomic.Int32
			tr, dials := localWire(t, func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				if r.TLS == nil || r.Method != "POST" || r.URL.Path != "/chat/completions" {
					t.Error("unexpected protocol")
				}
				success(w, r)
			}, nil)
			tr.DisableKeepAlives = cold
			p := httpProvider(offlineKey, tr)
			state := &TaskState{}
			ctx := context.WithValue(context.Background(), exchangeSink{}, state)
			for i := 1; i <= 8; i++ {
				state.Requests = i
				a, err := p(ctx, []byte("{}"), func(string) {})
				if err != nil || a.Output != 2 || state.Network[i-1].Reused != (!cold && i > 1) {
					t.Fatal(i, err, state.Network)
				}
			}
			want := int32(1)
			if cold {
				want = 8
			}
			if dials.Load() != want || posts.Load() != 8 {
				t.Fatal(dials.Load(), posts.Load())
			}
			t.Logf("POSTs=%d new connections=%d", posts.Load(), dials.Load())
		})
	}
}

func TestTransportReconnect(t *testing.T) {
	var posts atomic.Int32
	tr, dials := localWire(t, func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		success(w, r)
	}, func(i int32) error {
		if i == 1 {
			return &net.DNSError{IsTemporary: true, Name: "private-domain", Err: "secret-dns-error"}
		}
		return nil
	})
	w, _, _ := fixture(t)
	w.requestLimit = 1
	r := turn{w, Permit{}, httpProvider(offlineKey, tr), func(string) {}, nil}
	if err := r.run(context.Background(), "q"); err != nil {
		t.Fatal(err)
	}
	if dials.Load() != 2 || posts.Load() != 1 || w.Unknown != 0 || w.Requests != 1 || w.Input != 9 || w.Output != 2 || len(w.Task.Network) != 2 {
		t.Fatal("request or cost mismatch", w.Task)
	}
	x, y := w.Task.Network[0], w.Task.Network[1]
	if x.Stage != "dns" || x.Usage != "not sent" || y.Status != 200 || y.Attempt != 2 || y.Request != 1 {
		t.Fatal(x, y)
	}
	if w.start(w.ID, false) != nil {
		t.Fatal("resume")
	}
	report, err := w.local(context.Background(), "/network", false)
	if err != nil || !strings.Contains(report, "dns/temporary") || !strings.Contains(report, "HTTP 200") {
		t.Fatal(report)
	}
	state, _ := json.Marshal(w.Session)
	for _, secret := range []string{offlineKey, "private-domain", "secret-dns-error", "Authorization", "api.deepseek.com"} {
		if strings.Contains(report+string(state), secret) {
			t.Fatal("secret in receipt")
		}
	}
}
func TestTransportPreSendStops(t *testing.T) {
	for _, c := range []struct {
		name  string
		err   error
		tries int32
	}{
		{"timeout", connTimeout, 2}, {"refused", connRefused, 1}, {"reset", connReset, 2},
		{"not-found", &net.DNSError{IsNotFound: true, Name: "private-domain"}, 1},
		{"cancel", context.Canceled, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, dials := localWire(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected POST") }, func(int32) error { return c.err })
			w, _, _ := fixture(t)
			r := turn{w, Permit{}, httpProvider(offlineKey, tr), func(string) {}, nil}
			e := r.run(context.Background(), "q")
			if !errors.Is(e, errNotSent) || dials.Load() != c.tries || w.Unknown != 0 || w.Pending || w.Task.Status != "not sent" || !strings.Contains(e.Error(), c.name) {
				t.Fatal(c.name, e, w.Task, dials.Load())
			}
		})
	}
}
func TestTransportCancelBackoff(t *testing.T) {
	tr, dials := localWire(t, success, func(int32) error { return connReset })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := httpProvider(offlineKey, tr)(ctx, []byte("{}"), func(string) { cancel() })
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errNotSent) || dials.Load() != 1 {
		t.Fatal("retry despite cancellation", err)
	}
}
func TestTransportBadCertificate(t *testing.T) {
	tr, dials := localWire(t, success, nil)
	tr.TLSClientConfig.ServerName = "wrong.invalid"
	_, err := httpProvider(offlineKey, tr)(context.Background(), []byte("{}"), func(string) {})
	if !errors.Is(err, errNotSent) || dials.Load() != 1 || !strings.Contains(err.Error(), "tls/certificate") || strings.Contains(err.Error(), "wrong.invalid") {
		t.Fatal(err, dials.Load())
	}
}

func TestTransportAfterSend(t *testing.T) {
	for _, kind := range []string{"lost", "short", "delay", "invalid", "wrong-type", "redirect", "401", "429", "500", "503"} {
		t.Run(kind, func(t *testing.T) {
			var posts atomic.Int32
			tr, dials := localWire(t, func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				switch kind {
				case "lost":
					conn, _, e := w.(http.Hijacker).Hijack()
					if e != nil {
						t.Error(e)
						return
					}
					conn.Close()
				case "short":
					w.Header().Set("Content-Length", "2000")
					io.WriteString(w, okReply)
				case "delay":
					select {
					case <-r.Context().Done():
					case <-time.After(time.Second):
					}
				case "invalid":
					io.WriteString(w, "{")
				case "wrong-type":
					w.Header().Set("Content-Type", "text/plain")
					io.WriteString(w, okReply)
				case "redirect":
					http.Redirect(w, r, "https://other.invalid/"+offlineKey, 307)
				default:
					code := map[string]int{"401": 401, "429": 429, "500": 500, "503": 503}[kind]
					w.Header().Set("Retry-After", "1")
					http.Error(w, offlineKey, code)
				}
			}, nil)
			if kind == "delay" {
				tr.ResponseHeaderTimeout = 100 * time.Millisecond
			}
			w, _, _ := fixture(t)
			r := turn{w, Permit{true, true}, httpProvider(offlineKey, tr), func(string) {}, nil}
			err := r.run(context.Background(), "q")
			if err == nil || errors.Is(err, errNotSent) || w.Unknown != 1 || w.Pending || len(w.Task.Network) != 1 || len(w.View) != 1 || len(w.Checks) != 0 {
				t.Fatal(err, w.Task)
			}
			record := w.Task.Network[0]
			if kind == "short" && (record.Stage != "body" || record.Result != "eof") {
				t.Fatal(record)
			}
			if kind == "delay" && (record.Result != "timeout" || record.Stage != "headers") {
				t.Fatal(record)
			}
			if strings.Contains(err.Error()+w.info()+w.networkReport(), offlineKey) {
				t.Fatal("reflected key")
			}
			if w.start(w.ID, false) != nil || r.run(context.Background(), "/continue") == nil || w.Requests != 1 || posts.Load() != 1 || dials.Load() != 1 {
				t.Fatal("ambiguous request replayed")
			}
		})
	}
}

func TestTransportTraceIsNotProof(t *testing.T) {
	// A reset alone is never proof the POST failed before delivery.
	for _, e := range []error{connReset, io.ErrUnexpectedEOF, context.DeadlineExceeded, &net.DNSError{IsTemporary: true}} {
		hits := 0
		tr := fakeWire(func(r *http.Request) (*http.Response, error) {
			hits++
			r.Body.Close()
			return nil, e
		})
		_, err := httpProvider(offlineKey, tr)(context.Background(), []byte("{}"), func(string) {})
		if hits != 1 || err == nil || errors.Is(err, errNotSent) {
			t.Fatal(e, err, hits)
		}
	}
	trace := requestTrace{start: time.Now()}
	hooks := trace.hooks()
	hooks.GotConn(httptrace.GotConnInfo{Reused: true})
	hooks.TLSHandshakeDone(tls.ConnectionState{}, connReset)
	x, noConn, _ := trace.snapshot(1)
	if !x.Reused || noConn {
		t.Fatal("handshake raced with reused connection")
	}
}

func TestTransportLostSecondResponse(t *testing.T) {
	var posts atomic.Int32
	tr, dials := localWire(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []Message }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 {
			t.Error("bad request")
			return
		}
		if posts.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			msg := Message{Role: "assistant", Calls: []Call{{"r", "function", Function{"read", `{"path":"x.md"}`}}}}
			json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls", "message": msg}},
				"usage":   map[string]int{"prompt_tokens": 17, "completion_tokens": 5},
			})
			return
		}
		if req.Messages[len(req.Messages)-1].ID != "r" {
			t.Error("missing read result")
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}, nil)
	w, _, _ := fixture(t)
	r := turn{w, Permit{true, true}, httpProvider(offlineKey, tr), func(string) {}, nil}
	if r.run(context.Background(), "inspect") == nil || w.Unknown != 1 || w.Requests != 2 || w.Input != 17 || w.Output != 5 || w.Pending {
		t.Fatal("incorrect accounting")
	}
	if w.start(w.ID, false) != nil || len(w.Task.Network) != 2 || w.Task.Status != "usage unresolved" {
		t.Fatal("lost receipt")
	}
	last := w.Task.Network[1]
	if last.Request != 2 || last.Attempt != 1 || last.Stage != "headers" || !last.Reused || last.Usage != "usage unknown" {
		t.Fatal(w.networkReport())
	}
	if r.run(context.Background(), "/continue") == nil || posts.Load() != 2 || dials.Load() != 1 || len(changes(w.Base, w.View)) != 0 {
		t.Fatal("replayed after an ambiguous failure")
	}
	t.Log(w.networkReport())
}

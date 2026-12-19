package picore

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"time"
)

// These are the only transport details that cross the session boundary.
// Never store request/response bodies, URLs, headers, IPs or raw error text.
type Exchange struct {
	Request, Attempt       int
	Stage, Result, Usage   string
	Status                 int
	Reused                 bool
	ElapsedMS, FirstByteMS int64
}

func (x Exchange) String() string {
	status := ""
	if x.Status != 0 {
		status = fmt.Sprintf(" HTTP %d", x.Status)
	}
	return fmt.Sprintf("#%d.%d %s/%s%s · %d ms · reused=%t · %s", x.Request, x.Attempt, x.Stage, x.Result, status, x.ElapsedMS, x.Reused, x.Usage)
}
func (w *Workspace) networkReport() string {
	if w.Task == nil || len(w.Task.Network) == 0 {
		return "No HTTP diagnostics recorded for this task."
	}
	var lines []string
	for _, x := range w.Task.Network {
		lines = append(lines, x.String())
	}
	return strings.Join(lines, "\n")
}

type exchangeSink struct{}

func recordExchange(ctx context.Context, x Exchange) {
	if task, ok := ctx.Value(exchangeSink{}).(*TaskState); ok {
		x.Request = task.Requests
		task.Network = append(task.Network, x)
	}
}

// Only a dial that returned no connection may issue this marker. The
// original error stays inside the transport, never in the public error.
type dialFailure struct{ error }

func (e *dialFailure) Unwrap() error { return e.error }

type dialFunc func(context.Context, string, string) (net.Conn, error)

func modelTransport(dial dialFunc) *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Transport{
		Protocols: protocols,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial(ctx, network, addr)
			if err != nil && c == nil {
				return nil, &dialFailure{err}
			}
			return c, err
		},
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 90 * time.Second,
		MaxIdleConns: 1, MaxIdleConnsPerHost: 1, MaxConnsPerHost: 1, MaxResponseHeaderBytes: 16384,
	}
}
func liveProvider(key string) Provider {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return httpProvider(key, modelTransport(dialer.DialContext))
}

// Trace hooks may run concurrently, even after RoundTrip returns. They
// mutate only this private per-attempt object, never a live session.
type requestTrace struct {
	mu                           sync.Mutex
	start                        time.Time
	stage                        string
	tlsFailed, connected, reused bool
	firstByte                    time.Duration
}

func (t *requestTrace) hooks() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if !t.connected {
				t.stage = "dns"
			}
		},
		ConnectStart: func(string, string) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if !t.connected {
				t.stage = "connect"
			}
		},
		TLSHandshakeStart: func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if !t.connected {
				t.stage = "tls"
			}
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, e error) { t.mu.Lock(); defer t.mu.Unlock(); t.tlsFailed = e != nil },
		GotConn: func(i httptrace.GotConnInfo) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.connected = true
			t.reused = i.Reused
			t.stage = "write"
		},
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.connected = true
			if i.Err == nil && t.firstByte == 0 {
				t.stage = "headers"
			}
		},
		GotFirstResponseByte: func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.connected = true
			t.firstByte = time.Since(t.start)
			t.stage = "headers"
		},
	}
}

var errNotSent = errors.New("request not sent")

func (t *requestTrace) snapshot(attempt int) (Exchange, bool, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Exchange{Attempt: attempt, Stage: t.stage, Reused: t.reused, ElapsedMS: time.Since(t.start).Milliseconds(), FirstByteMS: t.firstByte.Milliseconds(), Usage: "usage unknown"}, !t.connected, t.tlsFailed
}

// Only explicit failure of the dial or the TLS handshake proves a POST did
// not start. Missing trace events alone never authorize another attempt.
func classify(x *Exchange, e error, noConn bool) (unsent, retry bool) {
	var dial *dialFailure
	var dns *net.DNSError
	var n net.Error
	var cert *tls.CertificateVerificationError
	var unknownCA x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var outer *url.Error
	if errors.As(e, &outer) {
		e = outer.Err
	}
	if errors.As(e, &dial) {
		x.Stage = "connect"
		e = dial.error
	}
	if errors.As(e, &dns) {
		x.Stage = "dns"
	}
	switch {
	case errors.Is(e, context.Canceled):
		x.Result = "cancelled"
	case errors.As(e, &cert) || errors.As(e, &unknownCA) || errors.As(e, &hostname) || errors.As(e, &invalid):
		x.Stage = "tls"
		x.Result = "certificate"
	case dns != nil && dns.IsNotFound:
		x.Result = "not-found"
	case errors.Is(e, context.DeadlineExceeded) || errors.Is(e, connTimeout) || errors.As(e, &n) && n.Timeout():
		x.Result = "timeout"
		retry = true
	case dns != nil && dns.IsTemporary:
		x.Result = "temporary"
		retry = true
	case errors.Is(e, connReset):
		x.Result = "reset"
		retry = true
	case errors.Is(e, connRefused):
		x.Result = "refused"
	case errors.Is(e, io.ErrUnexpectedEOF) || errors.Is(e, io.EOF):
		x.Result = "eof"
		retry = true
	default:
		x.Result = "failed"
	}
	unsent = noConn && dial != nil
	return unsent, retry
}

type observedBody struct {
	io.Reader
	err error
}

func (b *observedBody) Read(buf []byte) (int, error) {
	n, e := b.Reader.Read(buf)
	if e != nil && e != io.EOF {
		b.err = e
	}
	return n, e
}

func httpProvider(key string, transport http.RoundTripper) Provider {
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(parent context.Context, b []byte, emit func(string)) (answer, error) {
		var mode struct{ Stream bool }
		if len(key) < 12 || len(key) > 256 || len(b) > requestMax || bytes.Contains(b, []byte(key)) || json.Unmarshal(b, &mode) != nil {
			return answer{}, fmt.Errorf("invalid provider input: %w", errNotSent)
		}
		// Both connection attempts share a single request deadline.
		ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
		defer cancel()
		for attempt := 1; ; attempt++ {
			if ctx.Err() != nil {
				return answer{}, fmt.Errorf("%w: %w", ctx.Err(), errNotSent)
			}
			trace := &requestTrace{start: time.Now(), stage: "connect"}
			req, e := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace.hooks()), "POST", endpoint, bytes.NewReader(b))
			if e != nil {
				return answer{}, errNotSent
			}
			// Never let the transport rewind an application POST on a stale socket.
			req.GetBody = nil
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			res, e := client.Do(req)
			if e != nil {
				x, unconnected, failedTLS := trace.snapshot(attempt)
				unsent, temporary := classify(&x, e, unconnected)
				_, standard := transport.(*http.Transport)
				unsent = standard && (unsent || unconnected && failedTLS)
				if unsent {
					x.Usage = "not sent"
				}
				recordExchange(ctx, x)
				if !unsent {
					return answer{}, fmt.Errorf("provider %s/%s. Usage unknown. No automatic retry", x.Stage, x.Result)
				}
				if !temporary || attempt != 1 || ctx.Err() != nil {
					return answer{}, fmt.Errorf("provider %s/%s: %w", x.Stage, x.Result, errNotSent)
				}
				if e := waitToRetry(ctx, emit, x); e != nil {
					return answer{}, e
				}
				continue
			}
			body := &observedBody{Reader: res.Body}
			a, issue := receive(key, mode.Stream, res, body, emit)
			res.Body.Close()
			x, _, _ := trace.snapshot(attempt)
			x.Status = res.StatusCode
			x.Stage = "response"
			if a.Input > 0 && a.Output > 0 {
				x.Usage = "reported"
			}
			switch {
			case res.StatusCode != http.StatusOK:
				x.Result = "http-status"
			case body.err != nil:
				x.Stage = "body"
				classify(&x, body.err, false)
				// Even valid-looking bytes from a broken transfer never authorize calls.
				a.Message = Message{}
				issue = fmt.Errorf("provider body/%s. No automatic retry", x.Result)
			case errors.Is(issue, truncatedReply):
				x.Result = "output-limit"
			case issue != nil:
				x.Stage = "decode"
				x.Result = "invalid-reply"
				if mode.Stream {
					x.Result = "incomplete-or-invalid-stream"
				}
			default:
				x.Result = "ok"
			}
			recordExchange(ctx, x)
			return a, issue
		}
	}
}

type retrySettings struct{}

// This applies only to the existing, provably unsent connection retry.
// An ambiguous POST must never be replayed.
func waitToRetry(ctx context.Context, emit func(string), x Exchange) error {
	abort := make(chan struct{})
	if w, ok := ctx.Value(retrySettings{}).(*Workspace); ok {
		if w.noRetry {
			return errNotSent
		}
		w.retryWait.Store(&abort)
		defer w.retryWait.CompareAndSwap(&abort, nil)
	}
	emit(fmt.Sprintf("\n[Connection %s/%s before send. Reconnecting once.]\n", x.Stage, x.Result))
	select {
	case <-abort:
		return fmt.Errorf("reconnection stopped: %w", errNotSent)
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", ctx.Err(), errNotSent)
	case <-time.After(350 * time.Millisecond):
		return nil
	}
}
func (w *Workspace) abortRetry() bool {
	if ch := w.retryWait.Swap(nil); ch != nil {
		close(*ch)
		return true
	}
	return false
}

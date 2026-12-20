package picore

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestTransportDiagnosis(t *testing.T) {
	const private = "hidden-marker-value"
	p := httpProvider("offline-placeholder", fakeWire(func(r *http.Request) (*http.Response, error) {
		r.Body.Close()
		return nil, &net.DNSError{Name: private, Err: private, IsNotFound: true}
	}))
	_, err := p(context.Background(), []byte("{}"), func(string) {})
	if err == nil || !strings.Contains(err.Error(), "dns") || strings.Contains(err.Error(), private) {
		t.Fatal("missing safe DNS diagnosis", err)
	}
}

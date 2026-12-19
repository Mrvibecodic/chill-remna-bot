package remnawave

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"

	"remnabot/internal/model"
)

type logTransportFixture struct {
	err error
}

func (f logTransportFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &http.Response{StatusCode: http.StatusForbidden, Request: req}, nil
}

func TestAPILogClassifiesTypedTransportErrors(t *testing.T) {
	for _, tc := range []struct {
		label string
		err   error
		kind  APIErrorKind
	}{
		{"canceled", context.Canceled, APIErrorCanceled},
		{"timeout", context.DeadlineExceeded, APIErrorTimeout},
		{"dns", &net.DNSError{Err: "fixture", Name: "private.example"}, APIErrorDNS},
		{"tls", &tls.CertificateVerificationError{Err: errors.New("fixture")}, APIErrorTLS},
		{"refused", &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, APIErrorRefused},
		{"network", &net.OpError{Op: "read", Err: errors.New("fixture")}, APIErrorNetwork},
		{"opaque timeout text", errors.New("timeout looking opaque message"), APIErrorOther},
		{"HTTP error response", nil, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			c := New(model.PanelConfig{BaseURL: "https://example.test"})
			c.http.Transport = logTransportFixture{err: tc.err}
			resp, err := c.do(context.Background(), http.MethodGet, "/api/users?cursor=opaque-fixture", nil)
			if tc.err == nil {
				if err != nil || resp.StatusCode != http.StatusForbidden {
					t.Fatalf("response: %v, %v", resp, err)
				}
				resp.Body.Close()
			} else if err == nil {
				t.Fatal("transport failure was swallowed")
			}
			items := c.Logs()
			if len(items) != 1 || items[0].ErrorKind != tc.kind || (items[0].Err != "") != (tc.err != nil) {
				t.Fatalf("log entries: %+v", items)
			}
		})
	}
}

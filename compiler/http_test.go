//go:build !js && !wasip1

package compiler

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/nutria-lang/nutriac/token"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTryGetJSONResults(t *testing.T) {
	for _, tc := range []struct {
		name, body, code string
		status           int
		length           int64
		err              error
	}{
		{name: "decoded JSON", body: "42", status: 200, length: 2},
		{name: "null", body: "null", status: 200, length: 4},
		{name: "invalid JSON", body: "{", status: 200, length: 1, code: "invalid_json"},
		{name: "trailing content", body: "42 5", status: 200, length: 4, code: "invalid_json"},
		{name: "redirect", status: 302, code: "redirect"},
		{name: "server error", status: 503, code: "http_status"},
		{name: "known length cap", status: 200, length: sourceLimit + 1, code: "response_too_large"},
		{name: "streamed cap", status: 200, length: -1, body: strings.Repeat(" ", sourceLimit+1), code: "response_too_large"},
		{name: "exact cap", status: 200, length: -1, body: "42" + strings.Repeat(" ", sourceLimit-2)},
		{name: "timeout", err: context.DeadlineExceeded, code: "timeout"},
		{name: "network error", err: errors.New("upstream details should not appear"), code: "request_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) <= 0 || time.Until(deadline) > httpTimeout {
					t.Fatalf("missing or incorrect request deadline: %v", deadline)
				}
				calls++
				if req.Method != http.MethodGet || req.URL.Host != "api.example.com" || req.Header.Get("Accept") != "application/json" {
					t.Fatalf("request: %v", req)
				}
				if tc.err != nil {
					return nil, tc.err
				}
				header := make(http.Header)
				if tc.status == 302 {
					header.Set("Location", "https://other.example.com/%malformed")
				}
				return &http.Response{StatusCode: tc.status, Header: header, ContentLength: tc.length, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			m := machine{network: networkPolicy{hosts: map[string]bool{"api.example.com": true}}}
			r := captureInput(func() any { return m.getJSON(token.Pos{}, "https://API.example.com.:443/data?key=secret", transport) })
			if calls != 1 {
				t.Fatal("expected one request, got", calls)
			}
			if tc.code != "" {
				if r.failure == nil || r.failure.code != tc.code || strings.Contains(r.failure.message, "secret") || strings.Contains(r.failure.message, "upstream details") {
					t.Fatalf("unexpected result: %+v", r.failure)
				}
			} else if r.failure != nil || tc.name == "null" && r.value != nil || tc.name != "null" && r.value != int64(42) {
				t.Fatalf("unexpected result: %+v", r)
			}
		})
	}
}

func TestTryGetJSONDeniesBeforeTransport(t *testing.T) {
	for _, tc := range []struct {
		url string
		all bool
	}{
		{"https://api.example.com/", false},
		{"https://sub.api.example.com/", false},
		{"http://api.example.com/", true},
		{"https://api.example.com:8443/", true},
		{"https://127.0.0.1/", true},
		{"https://[::1]/", true},
		{"https://service.internal/", true},
	} {
		t.Run(tc.url, func(t *testing.T) {
			transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("disallowed request reached transport")
				return nil, nil
			})
			m := machine{network: networkPolicy{all: tc.all, hosts: map[string]bool{"unrelated.example.com": true}}}
			var err error
			func() {
				defer m.captureDiagnostic(&err)
				_ = captureInput(func() any { return m.getJSON(token.Pos{Line: 3}, tc.url, transport) })
			}()
			var d *token.Diagnostic
			if !errors.As(err, &d) || d.Code != token.NetworkDenied || d.At.Line != 3 {
				t.Fatal(err)
			}
		})
	}
}

func TestPublicHTTPSDialer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ips    []string
		denied bool
	}{
		{"public v4", []string{"8.8.8.8"}, false},
		{"public v6", []string{"2606:4700:4700::1111"}, false},
		{"private", []string{"10.0.0.5"}, true},
		{"loopback", []string{"::1"}, true},
		{"IPv4-mapped private", []string{"::ffff:169.254.169.254"}, true},
		{"carrier-grade NAT", []string{"100.64.0.2"}, true},
		{"mixed", []string{"8.8.8.8", "192.168.0.1"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lookupCalls, dialCalls := 0, 0
			marker := errors.New("dummy dial failed")
			dialer := publicDialer(func(_ context.Context, network, host string) ([]netip.Addr, error) {
				lookupCalls++
				if network != "ip" || host != "api.example.com." {
					t.Fatalf("lookup %s %s", network, host)
				}
				var ips []netip.Addr
				for _, s := range tc.ips {
					ips = append(ips, netip.MustParseAddr(s))
				}
				return ips, nil
			}, func(_ context.Context, network, dest string) (net.Conn, error) {
				dialCalls++
				if dest != net.JoinHostPort(tc.ips[0], "443") {
					t.Fatalf("dial %s", dest)
				}
				return nil, marker
			})
			_, err := dialer(context.Background(), "tcp", "api.example.com:443")
			if lookupCalls != 1 || tc.denied && (!errors.Is(err, errNonPublicIP) || dialCalls != 0) || !tc.denied && (!errors.Is(err, marker) || dialCalls != 1) {
				t.Fatalf("lookup=%d dial=%d err=%v", lookupCalls, dialCalls, err)
			}
		})
	}
}

func TestEmbeddedHTTPSUsesRunContextAndDoesNotFollowRedirect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	policy, err := parseNetworkPolicy([]string{"example.org"})
	if err != nil {
		t.Fatal(err)
	}
	m := machine{embedded: &embeddedRun{ctx: ctx}, network: policy}
	calls := 0
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "example.org" || req.Method != http.MethodGet {
			t.Fatalf("unexpected request: %v", req)
		}
		if calls == 1 {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("42"))}, nil
		}
		cancel()
		if !errors.Is(req.Context().Err(), context.Canceled) {
			t.Fatal("request did not inherit the run context")
		}
		return &http.Response{
			StatusCode: 302, Header: http.Header{"Location": {"https://another.org/"}},
			Body: io.NopCloser(strings.NewReader("")),
		}, nil
	})
	r := captureInput(func() any { return m.getJSON(token.Pos{}, "https://example.org/data", transport) })
	if r.failure != nil || r.value != int64(42) {
		t.Fatalf("unexpected result: %+v", r)
	}
	r = captureInput(func() any { return m.getJSON(token.Pos{}, "https://example.org/redirect", transport) })
	if r.failure == nil || r.failure.code != "redirect" || calls != 2 {
		t.Fatalf("unexpected result: %+v; requests: %d", r, calls)
	}
}

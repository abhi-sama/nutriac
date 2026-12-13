//go:build !js && !wasip1

package compiler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/nutria-lang/nutriac/token"
)

const httpTimeout = 10 * time.Second

type networkPolicy struct {
	all   bool
	hosts map[string]bool
}

func parseNetworkPolicy(grants []string) (networkPolicy, error) {
	var p networkPolicy
	for _, raw := range grants {
		if raw == "all" {
			p.all = true
			continue
		}
		host := normalizeNetHost(raw)
		if host == "" {
			return networkPolicy{}, fmt.Errorf("--allow-net expects an exact hostname, IP address, or all")
		}
		if p.hosts == nil {
			p.hosts = make(map[string]bool)
		}
		p.hosts[host] = true
	}
	return p, nil
}

func normalizeNetHost(host string) string {
	if addr, err := netip.ParseAddr(host); err == nil && addr.Zone() == "" {
		return addr.String()
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if len(host) > 253 || !strings.Contains(host, ".") {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
	}
	return host
}

func (m *machine) requestJSON(at token.Pos, raw string) any {
	return m.getJSON(at, raw, boundedHTTPTransport())
}

func (m *machine) getJSON(at token.Pos, raw string, transport http.RoundTripper) any {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		failInput("invalid_url", "expected an absolute HTTPS URL without credentials or a fragment")
	}
	if !strings.EqualFold(u.Scheme, "https") || (u.Port() != "" && u.Port() != "443") {
		networkDenied(at, "http.TryGetJSON: only HTTPS on port 443 is allowed")
	}
	host := normalizeNetHost(u.Hostname())
	if host == "" {
		failInput("invalid_url", "expected a fully qualified HTTPS hostname or IP address")
	}
	if !m.network.all && !m.network.hosts[host] {
		if m.embedded != nil {
			networkDenied(at, "http.TryGetJSON: the Go host did not grant HTTPS access to "+host)
		}
		networkDenied(at, "http.TryGetJSON: network access to "+host+" is not allowed (use --allow-net="+host+")")
	}
	if addr, err := netip.ParseAddr(host); (err == nil && !publicNetIP(addr)) || localNetName(host) {
		networkDenied(at, "http.TryGetJSON: non-public network destinations are not allowed")
	}
	u.Scheme = "https"
	if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	parent := context.Background()
	if m.embedded != nil {
		parent = m.embedded.ctx
	}
	ctx, cancel := context.WithTimeout(parent, httpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		failInput("invalid_url", "invalid HTTPS URL")
	}
	req.Header.Set("Accept", "application/json")
	res, err := transport.RoundTrip(req)
	if err != nil {
		if errors.Is(err, errNonPublicIP) {
			networkDenied(at, "http.TryGetJSON: non-public network destinations are not allowed")
		}
		httpFailure(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode <= 399 {
		failInput("redirect", "HTTPS request returned HTTP %d; redirects are not followed", res.StatusCode)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		failInput("http_status", "HTTPS request returned HTTP %d", res.StatusCode)
	}
	if res.ContentLength > sourceLimit {
		failInput("response_too_large", "HTTPS response exceeds 1 MiB")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, sourceLimit+1))
	if err != nil {
		httpFailure(err)
	}
	if len(body) > sourceLimit {
		failInput("response_too_large", "HTTPS response exceeds 1 MiB")
	}
	return m.decodeJSON(at, body)
}

func httpFailure(err error) {
	var nerr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &nerr) && nerr.Timeout() {
		failInput("timeout", "HTTPS request timed out")
	}
	// Do not echo Go's URL errors: query parameters can contain credentials.
	failInput("request_failed", "HTTPS request failed")
}

// Use the transport directly: no redirect parsing (even for malformed
// Location headers), cookie jar or environment proxy.
func boundedHTTPTransport() *http.Transport {
	return &http.Transport{
		DialContext:            publicDialer(net.DefaultResolver.LookupNetIP, (&net.Dialer{}).DialContext),
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

var errNonPublicIP = errors.New("non-public network destination")

func localNetName(host string) bool {
	for _, suffix := range []string{"localhost", "local", "internal", "home.arpa"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// Resolve once and pass only the validated numeric address to the socket
// dialer. The HTTP transport still verifies TLS against the URL hostname.
func publicDialer(lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		var ips []netip.Addr
		if ip, err := netip.ParseAddr(host); err == nil {
			ips = []netip.Addr{ip}
		} else {
			ips, err = lookup(ctx, "ip", host+".")
			if err != nil {
				return nil, err
			}
		}
		if len(ips) == 0 {
			return nil, errors.New("no addresses for HTTPS host")
		}
		for _, ip := range ips {
			if !publicNetIP(ip) {
				return nil, errNonPublicIP
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		return nil, lastErr
	}
}

// IsGlobalUnicast alone also accepts several non-public special-use ranges.
var blockedNetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}
var globalNetIPv6 = netip.MustParsePrefix("2000::/3")

func publicNetIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalNetIPv6.Contains(ip)) {
		return false
	}
	for _, p := range blockedNetPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

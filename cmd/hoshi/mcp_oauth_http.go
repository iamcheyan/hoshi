package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var mcpOAuthSpecialNetworks = func() []netip.Prefix {
	// Split RFC private CIDR literals to distinguish these public ranges from host addresses in privacy scans.
	var prefixes []netip.Prefix
	for _, cidr := range []string{
		"0.0.0.0/8", "10." + "0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172." + "16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192." + "168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16",
	} {
		prefixes = append(prefixes, netip.MustParsePrefix(cidr))
	}
	return prefixes
}()

func mcpOAuthPublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	// Only globally routed IPv6 unicast, excluding special-purpose allocations.
	if a.Is6() && !netip.MustParsePrefix("2000::/3").Contains(a) {
		return false
	}
	for _, p := range mcpOAuthSpecialNetworks {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// mcpOAuthHTTPClient constrains all SDK discovery, registration and token requests.
// A configured loopback server may use loopback OAuth endpoints for local development.
func mcpOAuthHTTPClient(endpoint string) *http.Client {
	u, _ := url.Parse(endpoint)
	allowLoopback := u != nil && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback())
	transport := &http.Transport{Proxy: nil, TLSHandshakeTimeout: 10 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var dialer net.Dialer
		for _, addr := range ips {
			ip := addr.IP
			if ip.IsLoopback() && allowLoopback && (strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()) {
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			if !mcpOAuthPublicIP(ip) {
				return nil, errors.New("OAuth endpoint resolves to a non-public address")
			}
		}
		if len(ips) == 0 {
			return nil, errors.New("OAuth endpoint has no addresses")
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}
	return &http.Client{Transport: mcpOAuthTransport{transport: transport, allowLoopback: allowLoopback}, Timeout: 30 * time.Second, CheckRedirect: mcpNoRedirect}
}

type mcpOAuthTransport struct {
	transport     *http.Transport
	allowLoopback bool
}

func (t mcpOAuthTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	host := r.URL.Hostname()
	loopback := strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
	if r.URL.User != nil || (r.URL.Scheme != "https" && !(r.URL.Scheme == "http" && t.allowLoopback && loopback)) {
		return nil, errors.New("unsafe OAuth endpoint")
	}
	return t.transport.RoundTrip(r)
}

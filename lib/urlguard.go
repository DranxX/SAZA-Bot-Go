package lib

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

// URL guard: outbound fetches may only target public hosts over http/https.
// Validation runs at dial time (Transport Control hook), so DNS rebinding to
// localhost/private/reserved addresses is rejected on the actual connection.

// ValidateExternalURL parses raw and enforces scheme + host presence.
func ValidateExternalURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("only http/https URLs are allowed")
	}
	if u.Host == "" {
		return nil, fmt.Errorf("URL host is required")
	}
	return u, nil
}

// SafeDialer returns a dialer that refuses connections to non-public addresses.
func SafeDialer() *net.Dialer {
	return &net.Dialer{
		Timeout: 15 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("non-IP connect address")
			}
			if IsForbiddenIP(ip) {
				return fmt.Errorf("address resolves to a forbidden IP range")
			}
			return nil
		},
	}
}

// SafeHTTPClient returns a client whose connections can only reach public addresses.
// Redirects are revalidated automatically — every hop dials through the guarded dialer.
func SafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: SafeDialer().DialContext,
		},
	}
}

// IsForbiddenIP reports whether ip is loopback, private, reserved, or otherwise non-public.
func IsForbiddenIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	for _, cidr := range extraForbiddenCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// Ranges the net.IP helpers above do not already cover.
var extraForbiddenCIDRs = mustParseCIDRs([]string{
	"100.64.0.0/10",   // CGNAT
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // TEST-NET-1
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"240.0.0.0/4",     // reserved
	"2001:db8::/32",   // IPv6 documentation
})

func mustParseCIDRs(cidrs []string) []*net.IPNet {
	parsed := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, ipNet, err := net.ParseCIDR(c)
		if err != nil {
			panic(fmt.Sprintf("bad CIDR %q: %v", c, err))
		}
		parsed = append(parsed, ipNet)
	}
	return parsed
}

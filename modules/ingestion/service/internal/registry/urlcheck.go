package registry

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

// blockedHosts are names of cloud metadata endpoints, refused whatever they
// resolve to.
var blockedHosts = map[string]bool{
	"metadata":                 true,
	"metadata.google.internal": true,
	"instance-data":            true,
}

// blockedAddr reports whether ip may never be a service address: link-local
// (which holds the cloud metadata endpoint 169.254.169.254 and its IPv6
// counterpart), unspecified and multicast addresses, and the metadata
// addresses outside the link-local range. Loopback and private addresses are
// allowed: services run next to Knowcelium, on the same host or network.
func blockedAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	switch {
	case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsInterfaceLocalMulticast(),
		ip.IsMulticast(), ip.IsUnspecified():
		return true
	}
	for _, p := range []string{"fd00:ec2::254/128", "100.100.100.200/32", "192.0.0.192/32"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return true
		}
	}
	return false
}

// ParseServiceURL checks the syntax of the base URL of a service and returns
// it without a trailing slash. It refuses, always and whatever allowHTTP says,
// an address in a blocked range (see blockedAddr) and a metadata host name;
// plain http is refused unless allowHTTP. Names are not resolved here
// (CheckResolved does) so registering needs no lookup.
func ParseServiceURL(raw string, allowHTTP bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("must be an absolute URL such as https://connector.example.com")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP {
			return "", errors.New("uses http, which is refused unless an administrator allows http for this service")
		}
	default:
		return "", errors.New("must start with https:// (or http:// when allowed)")
	}
	if u.User != nil {
		return "", errors.New("must not contain a user name or password")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("must not contain a query or fragment")
	}
	host := strings.ToLower(u.Hostname())
	if blockedHosts[host] || strings.HasSuffix(host, ".metadata.google.internal") {
		return "", errors.New("is a cloud metadata address, which is never allowed")
	}
	if ip, err := netip.ParseAddr(host); err == nil && blockedAddr(ip) {
		return "", errors.New("is a link-local or metadata address, which is never allowed")
	}
	u.Host = strings.ToLower(u.Host)
	return strings.TrimRight(u.String(), "/"), nil
}

// Resolver looks up host names; net.DefaultResolver in production.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// CheckResolved refuses a host name that resolves to a blocked address.
// Names that do not resolve pass: the service is then simply unreachable.
func CheckResolved(ctx context.Context, r Resolver, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return nil // a literal, checked by ParseServiceURL
	}
	addrs, err := r.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if blockedAddr(a) {
			return errors.New("resolves to a link-local or metadata address, which is never allowed")
		}
	}
	return nil
}

// safeControl is a net.Dialer Control that refuses to connect to a blocked
// address. It sees the resolved address, so it also stops a name that
// resolved to a harmless address when it was checked and to a blocked one
// when it is dialled (DNS rebinding).
func safeControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("not an IP address: %q", host)
	}
	if blockedAddr(ip) {
		return errors.New("refused: link-local or metadata address")
	}
	return nil
}

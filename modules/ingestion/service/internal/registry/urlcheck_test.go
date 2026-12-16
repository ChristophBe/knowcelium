package registry

import (
	"net"
	"net/netip"
	"testing"
)

func TestParseServiceURL(t *testing.T) {
	tests := []struct {
		raw       string
		allowHTTP bool
		want      string // empty: refused
	}{
		{"https://connector.example.com", false, "https://connector.example.com"},
		{" https://Connector.Example.com/base/ ", false, "https://connector.example.com/base"},
		{"https://10.0.0.5:8443", false, "https://10.0.0.5:8443"},
		{"http://localhost:8080", true, "http://localhost:8080"},
		{"http://localhost:8080", false, ""},
		{"ftp://x.example.com", true, ""},
		{"https://", false, ""},
		{"example.com", false, ""},
		{"https://a:b@example.com", false, ""},
		{"https://example.com?x=1", false, ""},
		{"https://example.com#x", false, ""},
		// Always refused, with and without allow_http.
		{"http://169.254.169.254/latest/meta-data", true, ""},
		{"https://169.254.169.254", false, ""},
		{"https://169.254.0.1", false, ""},
		{"https://[fe80::1]:9000", false, ""},
		{"https://[::ffff:169.254.169.254]", false, ""},
		{"http://[fd00:ec2::254]", true, ""},
		{"http://100.100.100.200", true, ""},
		{"https://0.0.0.0", false, ""},
		{"https://[::]", false, ""},
		{"https://224.0.0.1", false, ""},
		{"http://metadata.google.internal", true, ""},
		{"https://METADATA.GOOGLE.INTERNAL", false, ""},
	}
	for _, tt := range tests {
		got, err := ParseServiceURL(tt.raw, tt.allowHTTP)
		if tt.want == "" {
			if err == nil {
				t.Errorf("ParseServiceURL(%q, %v) = %q, want an error", tt.raw, tt.allowHTTP, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseServiceURL(%q, %v) = %q, %v; want %q", tt.raw, tt.allowHTTP, got, err, tt.want)
		}
	}
}

func TestBlockedAddr(t *testing.T) {
	for _, s := range []string{"169.254.169.254", "169.254.1.1", "fe80::1", "::ffff:169.254.169.254", "fd00:ec2::254", "100.100.100.200", "0.0.0.0", "ff02::1"} {
		if !blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s is not blocked", s)
		}
	}
	for _, s := range []string{"127.0.0.1", "::1", "10.1.2.3", "192.168.1.1", "172.16.0.9", "203.0.113.5", "2001:db8::1"} {
		if blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s is blocked", s)
		}
	}
}

func TestSafeControlRefusesBlockedAddressesAtDialTime(t *testing.T) {
	for addr, refused := range map[string]bool{
		"169.254.169.254:80": true, "[fe80::1]:443": true, "127.0.0.1:80": false, "10.0.0.1:443": false,
	} {
		err := safeControl("tcp", addr, nil)
		if (err != nil) != refused {
			t.Errorf("safeControl(%s) = %v, refused = %v", addr, err, refused)
		}
	}
	d := net.Dialer{Control: safeControl}
	if conn, err := d.DialContext(t.Context(), "tcp", "169.254.169.254:80"); err == nil {
		_ = conn.Close()
		t.Error("the dialer connected to the metadata address")
	}
}

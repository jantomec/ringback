package main

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Behind a reverse proxy the hub trusts (`proxy`), the visitor's address is the last the proxy
// added to X-Forwarded-For; from anyone else, the header is ignored. An https url makes the
// portal's cookies Secure though the hub serves plain HTTP.
func TestBehindAProxy(t *testing.T) {
	old, _ := os.ReadFile(configPath)
	defer os.WriteFile(configPath, old, 0o600)
	config := strings.Replace(string(old), "listen", "proxy = \"10.0.0.1\"\nurl = \"https://ringback.example.dev\"\nlisten", 1)
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	request := func(from, forwarded string) string {
		r := httptest.NewRequest("GET", "/portal/", nil)
		r.RemoteAddr = from
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		return address(r)
	}
	cases := []struct{ from, forwarded, want string }{
		{"10.0.0.1:51234", "10.0.0.11", "10.0.0.11"},          // through the proxy
		{"10.0.0.1:51234", "6.6.6.6, 10.0.0.51", "10.0.0.51"}, // the hop the proxy added, not what the visitor said
		{"10.0.0.1:51234", "", "10.0.0.1"},                    // the proxy itself
		{"10.0.0.11:51234", "1.2.3.4", "10.0.0.11"},           // not the proxy: ignored
		{"10.0.0.1:51234", "not an address", "10.0.0.1"},
	}
	for _, c := range cases {
		if got := request(c.from, c.forwarded); got != c.want {
			t.Errorf("from %s, X-Forwarded-For %q: %s, want %s", c.from, c.forwarded, got, c.want)
		}
	}
	if servingTLS || !secureOrigin() {
		t.Error("an https url behind a proxy isn't a secure origin")
	}
	if _, why := passkeyParty(); why != "" {
		t.Errorf("passkeys behind the proxy: %s", why)
	}
}

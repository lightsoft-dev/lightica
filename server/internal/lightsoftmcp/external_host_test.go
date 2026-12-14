package lightsoftmcp

import (
	"net/http/httptest"
	"testing"
)

func TestNewOffWhenUnset(t *testing.T) {
	e, err := New("", "")
	if err != nil || e != nil {
		t.Fatalf("New(\"\", \"\") = %v, %v; want nil, nil", e, err)
	}
	var nilHost *ExternalHost
	if nilHost.Matches(httptest.NewRequest("GET", "https://x/mcp", nil)) || nilHost.PublicURL() != "" || nilHost.AppURL() != "" {
		t.Fatal("nil ExternalHost must match nothing and return empty URLs")
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	cases := []struct{ pub, app string }{
		{"", "https://lightica.lightsoft.dev"},                                           // app without public
		{"http://lightica-mcp.lightsoft.dev", ""},                                        // not https
		{"https://lightica-mcp.lightsoft.dev/mcp", ""},                                   // path
		{"https://lightica-mcp.lightsoft.dev?x=1", ""},                                   // query
		{"https://u:p@lightica-mcp.lightsoft.dev", ""},                                   // credentials
		{"https://lightica-mcp.lightsoft.dev", "https://LIGHTICA-MCP.lightsoft.dev:443"}, // same host
		{"lightica-mcp.lightsoft.dev", ""},                                               // no scheme
	}
	for _, c := range cases {
		if _, err := New(c.pub, c.app); err == nil {
			t.Errorf("New(%q, %q) succeeded; want error", c.pub, c.app)
		}
	}
}

func TestMatchesBothHosts(t *testing.T) {
	e, err := New("https://Lightica-MCP.lightsoft.dev/", "https://lightica.lightsoft.dev")
	if err != nil {
		t.Fatal(err)
	}
	if e.PublicURL() != "https://lightica-mcp.lightsoft.dev" || e.AppURL() != "https://lightica.lightsoft.dev" {
		t.Fatalf("got %q %q", e.PublicURL(), e.AppURL())
	}
	for _, tc := range []struct {
		host, fwd string
		want      bool
	}{
		{"lightica-mcp.lightsoft.dev", "", true},
		{"LIGHTICA-MCP.lightsoft.dev:443", "", true},
		{"lightica.lightsoft.dev", "", true},
		{"127.0.0.1:8080", "lightica-mcp.lightsoft.dev", true},
		{"team.example.ts.net:3443", "", false},
		{"127.0.0.1:8080", "", false},
		{"lightica-mcp.lightsoft.dev.evil.example", "", false},
	} {
		r := httptest.NewRequest("GET", "/w/team/mcp", nil)
		r.Host = tc.host
		if tc.fwd != "" {
			r.Header.Set("X-Forwarded-Host", tc.fwd)
		}
		if got := e.Matches(r); got != tc.want {
			t.Errorf("Matches(host=%q fwd=%q) = %v; want %v", tc.host, tc.fwd, got, tc.want)
		}
	}
}

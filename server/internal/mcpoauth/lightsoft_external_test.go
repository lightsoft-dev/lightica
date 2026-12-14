package mcpoauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/multica-ai/multica/server/internal/lightsoftmcp"
)

func lightsoftTestService(t *testing.T) *Service {
	t.Helper()
	ext, err := lightsoftmcp.New("https://lightica-mcp.lightsoft.dev", "https://lightica.lightsoft.dev")
	if err != nil {
		t.Fatal(err)
	}
	return New(Config{
		AppURL:       "https://team.example.ts.net:3443",
		PublicAPIURL: "https://team.example.ts.net:3443",
		External:     ext,
	})
}

func reqOn(host, path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = host
	return r
}

func TestLightsoftExternalMetadataUsesExternalHost(t *testing.T) {
	s := lightsoftTestService(t)

	w := httptest.NewRecorder()
	s.HandleProtectedResourceMetadata(w, reqOn("lightica-mcp.lightsoft.dev", "/.well-known/oauth-protected-resource/w/team/mcp"))
	var prm map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &prm); err != nil {
		t.Fatal(err)
	}
	if prm["resource"] != "https://lightica-mcp.lightsoft.dev/w/team/mcp" {
		t.Fatalf("resource = %v", prm["resource"])
	}

	w = httptest.NewRecorder()
	s.HandleAuthorizationServerMetadata(w, reqOn("lightica-mcp.lightsoft.dev", "/.well-known/oauth-authorization-server"))
	var asm map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &asm); err != nil {
		t.Fatal(err)
	}
	if asm["issuer"] != "https://lightica-mcp.lightsoft.dev" || asm["token_endpoint"] != "https://lightica-mcp.lightsoft.dev/oauth/token" {
		t.Fatalf("metadata = %v", asm)
	}
}

func TestLightsoftExternalAuthorizeRedirectsToAccessWebApp(t *testing.T) {
	s := lightsoftTestService(t)
	w := httptest.NewRecorder()
	s.HandleAuthorizeRedirect(w, reqOn("lightica-mcp.lightsoft.dev", "/oauth/authorize?client_id=c&state=s"))
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "https://lightica.lightsoft.dev/oauth/authorize?client_id=c&state=s" {
		t.Fatalf("Location = %q", loc)
	}
}

func TestLightsoftConsentHostKeepsExternalIssuer(t *testing.T) {
	s := lightsoftTestService(t)
	// The consent page's API calls reach the backend on the Access host; the
	// authorization response's iss and the resource check must still name the
	// external MCP host that Claude discovered.
	r := reqOn("lightica.lightsoft.dev", "/api/oauth/mcp/client")
	if got := s.PublicOrigin(r); got != "https://lightica-mcp.lightsoft.dev" {
		t.Fatalf("PublicOrigin on consent host = %q", got)
	}
	slug, err := s.validateAndExtractResourceSlug(r, "https://lightica-mcp.lightsoft.dev/w/team/mcp")
	if err != nil || slug != "team" {
		t.Fatalf("validate resource = %q, %v", slug, err)
	}
}

func TestLightsoftTailnetUnchanged(t *testing.T) {
	s := lightsoftTestService(t)
	r := reqOn("team.example.ts.net:3443", "/api/w/team/mcp")
	if got := s.PublicOrigin(r); got != "https://team.example.ts.net:3443" {
		t.Fatalf("PublicOrigin = %q", got)
	}
	if got := s.WebAppOrigin(r); got != "https://team.example.ts.net:3443" {
		t.Fatalf("WebAppOrigin = %q", got)
	}
}

package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/lightsoftmcp"
)

func TestLightsoftMCPAuthChallengeNamesExternalHost(t *testing.T) {
	ext, err := lightsoftmcp.New("https://lightica-mcp.lightsoft.dev", "https://lightica.lightsoft.dev")
	if err != nil {
		t.Fatal(err)
	}
	mw := LightsoftMCPAuth(nil, nil, "https://team.example.ts.net:3443", ext)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("handler reached without a token") }))

	for host, want := range map[string]string{
		"lightica-mcp.lightsoft.dev":        `resource_metadata="https://lightica-mcp.lightsoft.dev/.well-known/oauth-protected-resource/w/team/mcp"`,
		"team.example.ts.net:3443": `resource_metadata="https://team.example.ts.net:3443/.well-known/oauth-protected-resource/w/team/mcp"`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/w/team/mcp", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d", host, w.Code)
		}
		if got := w.Header().Get("WWW-Authenticate"); !strings.Contains(got, want) {
			t.Fatalf("%s: WWW-Authenticate = %q; want %s", host, got, want)
		}
	}
}

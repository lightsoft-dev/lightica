package middleware

import (
	"net/http"

	db "github.com/multica-ai/multica/server/pkg/db/generated"

	"github.com/multica-ai/multica/server/internal/auth"
	"github.com/multica-ai/multica/server/internal/lightsoftmcp"
)

// LightsoftMCPAuth is MCPAuthWithPublicURL with the Lightsoft fork's external
// MCP host: a request that arrives on that host gets its 401 challenge's
// resource_metadata URL on the external origin, so Claude (calling from
// Anthropic's servers) never sees the tailnet address. Every other request
// keeps upstream behaviour. Token checks are identical on both paths.
func LightsoftMCPAuth(queries *db.Queries, patCache *auth.PATCache, publicAPIURL string, external *lightsoftmcp.ExternalHost) func(http.Handler) http.Handler {
	upstream := MCPAuthWithPublicURL(queries, patCache, publicAPIURL)
	if external == nil {
		return upstream
	}
	ext := MCPAuthWithPublicURL(queries, patCache, external.PublicURL())
	return func(next http.Handler) http.Handler {
		viaUpstream := upstream(next)
		viaExternal := ext(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if external.Matches(r) {
				viaExternal.ServeHTTP(w, r)
				return
			}
			viaUpstream.ServeHTTP(w, r)
		})
	}
}

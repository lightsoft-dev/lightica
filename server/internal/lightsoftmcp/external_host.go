// Package lightsoftmcp lets Claude's custom connectors reach the public
// Multica MCP gateway from outside the tailnet (Lightsoft fork).
//
// The MCP gateway gets its own public hostname (LIGHTSOFT_MCP_PUBLIC_URL, e.g.
// https://lightica-mcp.lightsoft.dev) that carries only the MCP and OAuth
// machine endpoints and sits outside Cloudflare Access, because Claude calls it
// from Anthropic's servers and cannot pass an Access login. The OAuth consent
// page stays on the team web client behind Cloudflare Access
// (LIGHTSOFT_MCP_APP_URL, e.g. https://lightica.lightsoft.dev), so a person
// approves the connection after Access's email one-time PIN, from any device,
// without the tailnet.
//
// Requests that arrive on either of those two hosts use them as the OAuth
// issuer / resource origin and the consent page origin. Every other host
// (the tailnet :3443/:3444 addresses, localhost) keeps upstream behaviour
// (MULTICA_PUBLIC_URL / MULTICA_APP_URL).
package lightsoftmcp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const (
	envPublicURL = "LIGHTSOFT_MCP_PUBLIC_URL"
	envAppURL    = "LIGHTSOFT_MCP_APP_URL"
)

// ExternalHost is the external MCP hostname pair. A nil *ExternalHost is
// valid and matches nothing, so callers need no nil checks.
type ExternalHost struct {
	publicURL string
	appURL    string
	hosts     map[string]bool
}

// FromEnv reads LIGHTSOFT_MCP_PUBLIC_URL and LIGHTSOFT_MCP_APP_URL. It returns
// (nil, nil) when LIGHTSOFT_MCP_PUBLIC_URL is unset.
func FromEnv() (*ExternalHost, error) {
	return New(os.Getenv(envPublicURL), os.Getenv(envAppURL))
}

// New builds an ExternalHost. publicURL is required for a non-nil result;
// appURL is optional (without it the consent page stays on MULTICA_APP_URL).
// Both must be bare https origins without a path.
func New(publicURL, appURL string) (*ExternalHost, error) {
	publicURL = strings.TrimSpace(publicURL)
	appURL = strings.TrimSpace(appURL)
	if publicURL == "" {
		if appURL != "" {
			return nil, fmt.Errorf("%s is set without %s", envAppURL, envPublicURL)
		}
		return nil, nil
	}
	pubOrigin, pubHost, err := parseOrigin(envPublicURL, publicURL)
	if err != nil {
		return nil, err
	}
	e := &ExternalHost{publicURL: pubOrigin, hosts: map[string]bool{pubHost: true}}
	if appURL != "" {
		appOrigin, appHost, err := parseOrigin(envAppURL, appURL)
		if err != nil {
			return nil, err
		}
		if appHost == pubHost {
			// Upstream's /oauth/authorize redirect refuses a consent origin equal
			// to the issuer, and the MCP host must not serve the web app.
			return nil, fmt.Errorf("%s and %s must be different hosts", envPublicURL, envAppURL)
		}
		e.appURL = appOrigin
		e.hosts[appHost] = true
	}
	return e, nil
}

func parseOrigin(name, raw string) (origin, host string, err error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", name, err)
	}
	if u.Scheme != "https" || u.Host == "" {
		return "", "", fmt.Errorf("%s must be an https origin, got %q", name, raw)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", "", fmt.Errorf("%s must be an origin without path, query or credentials, got %q", name, raw)
	}
	host = normalizeHost(u.Host)
	if host == "" {
		return "", "", errors.New(name + " has no host")
	}
	return "https://" + host, host, nil
}

// normalizeHost lowercases a host and drops the default https port.
func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	return strings.TrimSuffix(h, ":443")
}

// requestHost mirrors mcpoauth.RequestOrigin: X-Forwarded-Host first, then Host.
func requestHost(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0])
	if host == "" {
		host = r.Host
	}
	return normalizeHost(host)
}

// Matches reports whether r arrived on the external MCP host or the external
// consent (web app) host.
func (e *ExternalHost) Matches(r *http.Request) bool {
	if e == nil {
		return false
	}
	return e.hosts[requestHost(r)]
}

// PublicURL is the external MCP origin, e.g. https://lightica-mcp.lightsoft.dev.
func (e *ExternalHost) PublicURL() string {
	if e == nil {
		return ""
	}
	return e.publicURL
}

// AppURL is the external consent page origin, or "" when not configured.
func (e *ExternalHost) AppURL() string {
	if e == nil {
		return ""
	}
	return e.appURL
}

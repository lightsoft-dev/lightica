package main

import (
	"os/exec"
	"regexp"
	"strings"
)

// gh subcommands that manage the local gh installation or the human's own
// login; they always run with the machine account.
var ghPassthroughCommands = map[string]bool{
	"auth": true, "config": true, "extension": true, "ext": true, "alias": true,
	"completion": true, "help": true, "version": true, "--version": true, "--help": true, "-h": true,
}

// shouldUseApp decides whether this gh invocation runs with the App token:
// only inside a Multica agent run, never when the run already carries its own
// GitHub token (agent custom_env wins), and never for local-management
// subcommands.
func shouldUseApp(args []string, getenv func(string) string) bool {
	if getenv("MULTICA_AGENT_ID") == "" || getenv("LIGHTSOFT_GH_APP") == "off" {
		return false
	}
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		if getenv(k) != "" {
			return false
		}
	}
	if len(args) == 0 {
		return false
	}
	return !ghPassthroughCommands[args[0]]
}

var (
	apiPathOwner = regexp.MustCompile(`^/?(?:repos|orgs|users)/([^/{}?]+)`)
	githubURL    = regexp.MustCompile(`^(?:https?://|ssh://git@)github\.com[/:]([^/]+)/`)
	scpURL       = regexp.MustCompile(`^git@github\.com:([^/]+)/`)
	ownerRepo    = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]*)/[A-Za-z0-9._-]+$`)
)

// ghTargetOwner works out which account a gh invocation acts on, in the order
// gh itself resolves it: an explicit --repo, a URL or OWNER/REPO argument,
// the API path, GH_REPO, and finally the current directory's git remote.
func ghTargetOwner(args []string, getenv func(string) string, cwdRemote func() string) string {
	for i, a := range args {
		switch {
		case a == "-R" || a == "--repo":
			if i+1 < len(args) {
				return ownerFromRepoArg(args[i+1])
			}
		case strings.HasPrefix(a, "--repo="):
			return ownerFromRepoArg(strings.TrimPrefix(a, "--repo="))
		case strings.HasPrefix(a, "-R") && len(a) > 2:
			return ownerFromRepoArg(a[2:])
		}
	}
	for _, a := range args {
		if m := githubURL.FindStringSubmatch(a); m != nil {
			return m[1]
		}
	}
	if len(args) > 1 && args[0] == "api" {
		for _, a := range args[1:] {
			if m := apiPathOwner.FindStringSubmatch(a); m != nil {
				return m[1]
			}
		}
	}
	if len(args) > 2 && args[0] == "repo" {
		for _, a := range args[2:] {
			if strings.HasPrefix(a, "-") {
				break
			}
			if m := ownerRepo.FindStringSubmatch(a); m != nil {
				return m[1]
			}
		}
	}
	if v := getenv("GH_REPO"); v != "" {
		return ownerFromRepoArg(v)
	}
	return ownerFromRemoteURL(cwdRemote())
}

// ownerFromRepoArg parses gh's [HOST/]OWNER/REPO or a URL. A non-github.com
// host yields "" so the App token is never sent elsewhere.
func ownerFromRepoArg(v string) string {
	if o := ownerFromRemoteURL(v); o != "" {
		return o
	}
	parts := strings.Split(strings.Trim(v, "/"), "/")
	switch len(parts) {
	case 2:
		return parts[0]
	case 3:
		if strings.EqualFold(parts[0], "github.com") {
			return parts[1]
		}
	}
	return ""
}

func ownerFromRemoteURL(u string) string {
	u = strings.TrimSpace(u)
	if m := githubURL.FindStringSubmatch(u); m != nil {
		return m[1]
	}
	if m := scpURL.FindStringSubmatch(u); m != nil {
		return m[1]
	}
	return ""
}

// cwdRemoteURL returns the remote gh would treat as the base repository: the
// one marked by `gh repo set-default`, else origin.
func cwdRemoteURL() string {
	out, err := exec.Command("git", "config", "--get-regexp", `^remote\..*\.gh-resolved$`).Output()
	remote := "origin"
	if err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			k, v, _ := strings.Cut(line, " ")
			if v == "base" {
				remote = strings.TrimSuffix(strings.TrimPrefix(k, "remote."), ".gh-resolved")
				break
			}
		}
	}
	url, err := exec.Command("git", "remote", "get-url", remote).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(url))
}

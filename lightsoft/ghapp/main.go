// lightsoft-gh-app lets Multica agent runs on this machine push and open pull
// requests as the team's GitHub App instead of the machine owner's account.
//
// It is wired in by install.sh as two pieces:
//   - a git credential helper, enabled only for repositories inside Multica
//     task workspaces whose remote belongs to an allowed owner;
//   - a gh wrapper that adds GH_TOKEN for agent runs targeting an allowed owner.
//
// Anything else falls through to the machine's own gh login. Tokens are never
// printed except to git through the credential protocol, and never logged.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const usage = `usage: lightsoft-gh-app <command>

  git-credential <get|store|erase>  git credential helper (set up by install.sh)
  gh [args...]                      run gh, with the App token in agent runs
  identity                          print the App bot's git user.name and user.email
  check                             verify config, key and installations (prints no secrets)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := homeDir()
	switch os.Args[1] {
	case "gh":
		os.Exit(runGH(ctx, dir, os.Args[2:]))
	case "git-credential":
		if len(os.Args) < 3 {
			os.Exit(2)
		}
		app, err := openApp(dir)
		if err != nil {
			// Not set up: stay silent so git uses the next helper.
			if !errors.Is(err, errNotConfigured) {
				warn("git credential: %v; using the machine account", err)
			}
			return
		}
		owner, used, err := runCredential(ctx, app, os.Args[2], os.Stdin, os.Stdout)
		if err != nil {
			warn("git credential for %s: %v; using the machine account", owner, err)
		}
		if used {
			logUse(dir, "git", owner)
		}
	case "identity":
		app, err := openApp(dir)
		if err != nil {
			fatal(err)
		}
		id, err := app.identity(ctx)
		if err != nil {
			fatal(err)
		}
		fmt.Printf("name=%s\nemail=%s\n", id.Name, id.Email)
	case "check":
		if err := runCheck(ctx, dir); err != nil {
			fatal(err)
		}
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func openApp(dir string) (*App, error) {
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	return newApp(cfg, dir)
}

// runGH execs the real gh, adding GH_TOKEN when the App covers the target.
// Any failure to get a token falls back to the machine account with a
// warning rather than blocking the agent.
func runGH(ctx context.Context, dir string, args []string) int {
	cfg, cfgErr := loadConfig(dir)
	ghPath := cfg.GHPath
	if cfgErr != nil {
		ghPath = "/opt/homebrew/bin/gh"
	}
	if isWrapper(ghPath) {
		warn("gh_path %s points at the wrapper itself", ghPath)
		return 127
	}
	env := os.Environ()
	if cfgErr == nil && shouldUseApp(args, os.Getenv) {
		owner := ghTargetOwner(args, os.Getenv, cwdRemoteURL)
		if app, err := newApp(cfg, dir); err != nil {
			warn("gh: %v; using the machine account", err)
		} else if t, _, ok, err := app.tokenForOwner(ctx, owner); err != nil {
			warn("gh for %s: %v; using the machine account", owner, err)
		} else if ok {
			env = append(env, "GH_TOKEN="+t.Token)
			logUse(dir, "gh "+strings.Join(firstN(args, 2), " "), owner)
		}
	}
	if err := syscall.Exec(ghPath, append([]string{"gh"}, args...), env); err != nil {
		warn("exec %s: %v", ghPath, err)
		return 127
	}
	return 0
}

func isWrapper(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	return strings.HasPrefix(string(head[:n]), "#!") && strings.Contains(string(head[:n]), "lightsoft-gh-app")
}

func runCheck(ctx context.Context, dir string) error {
	app, err := openApp(dir)
	if err != nil {
		return err
	}
	id, err := app.identity(ctx)
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	fmt.Printf("app: %s (commit author %s <%s>)\n", id.Slug, id.Name, id.Email)
	fmt.Printf("gh: %s\n", app.cfg.GHPath)
	installed := 0
	for _, owner := range app.cfg.AllowedOwners {
		instID, err := app.installationID(ctx, owner)
		switch {
		case err != nil:
			return fmt.Errorf("%s: %w", owner, err)
		case instID == 0:
			fmt.Printf("%s: not installed\n", owner)
			continue
		}
		t, err := app.token(ctx, instID)
		if err != nil {
			return fmt.Errorf("%s: mint token: %w", owner, err)
		}
		installed++
		fmt.Printf("%s: installation %d, token ok until %s\n", owner, instID, t.ExpiresAt.Local().Format(time.RFC3339))
	}
	if installed == 0 {
		return errors.New("the App is not installed on any allowed owner")
	}
	return nil
}

func firstN(s []string, n int) []string {
	if len(s) < n {
		return s
	}
	return s[:n]
}

// logUse appends one line per credential handed out; it never records the
// token or command arguments beyond the gh subcommand.
func logUse(dir, what, owner string) {
	path := filepath.Join(dir, "logs", "use.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	if st, err := os.Stat(path); err == nil && st.Size() > 5<<20 {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	agent := os.Getenv("MULTICA_AGENT_NAME")
	if agent == "" {
		agent = "-"
	}
	fmt.Fprintf(f, "%s %s owner=%s agent=%s\n", time.Now().Format(time.RFC3339), what, owner, agent)
}

func warn(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "lightsoft-gh-app: "+format+"\n", a...)
}

func fatal(err error) {
	warn("%v", err)
	os.Exit(1)
}

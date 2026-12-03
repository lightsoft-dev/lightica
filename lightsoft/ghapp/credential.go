package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

// runCredential implements the git credential helper protocol
// (git-credential(1)). For github.com repositories owned by an allowed owner
// it answers "get" with the App installation token; for anything else it
// prints nothing, so git moves on to the next configured helper (the
// machine's gh login). It needs credential.useHttpPath=true to see the
// repository path.
func runCredential(ctx context.Context, app *App, op string, in io.Reader, out io.Writer) (owner string, used bool, err error) {
	attrs := readCredentialAttrs(in)
	if attrs["protocol"] != "https" || !strings.EqualFold(attrs["host"], "github.com") {
		return "", false, nil
	}
	owner, _, _ = strings.Cut(strings.TrimPrefix(attrs["path"], "/"), "/")
	switch op {
	case "get":
		t, _, ok, err := app.tokenForOwner(ctx, owner)
		if err != nil || !ok {
			return owner, false, err
		}
		fmt.Fprintf(out, "username=x-access-token\npassword=%s\npassword_expiry_utc=%d\n", t.Token, t.ExpiresAt.Unix())
		return owner, true, nil
	case "erase":
		// git erases a credential the server rejected; drop our cached copy so
		// the next "get" mints a fresh token.
		if owner == "" || !app.cfg.allowed(owner) || attrs["password"] == "" {
			return owner, false, nil
		}
		instID, err := app.installationID(ctx, owner)
		if err == nil && instID != 0 {
			app.dropToken(instID, attrs["password"])
		}
		return owner, false, nil
	}
	return owner, false, nil
}

func readCredentialAttrs(in io.Reader) map[string]string {
	attrs := map[string]string{}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			attrs[k] = v
		}
	}
	return attrs
}

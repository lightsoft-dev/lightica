package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/multica-ai/multica/server/internal/daemon/execenv"
)

func TestInheritedTaskCodexHome(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "workspace", "task", "codex-home")
	if inheritedTaskCodexHome(root, home) {
		t.Fatal("unmarked directory must not override a user's choice")
	}
	if err := execenv.EnsureWorkspacesRootMarker(root); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"", filepath.Join(root, "codex-home"), filepath.Join(root, "workspace", "task", "workdir", "codex-home"), filepath.Join(t.TempDir(), "a", "b", "codex-home")} {
		if inheritedTaskCodexHome(root, other) {
			t.Fatalf("misclassified custom home %q", other)
		}
	}
	if !inheritedTaskCodexHome(root, home) {
		t.Fatal("did not identify the home of a reclaimed task")
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	if !inheritedTaskCodexHome(root, home+string(os.PathSeparator)) {
		t.Fatal("did not identify a live task home")
	}
}

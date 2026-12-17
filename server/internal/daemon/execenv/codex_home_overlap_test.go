package execenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexHomeOverlapDoesNotReplaceSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	file := filepath.Join(home, "auth.json")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(path string) {
		t.Helper()
		if err := prepareCodexHome(path, testLogger()); err == nil || !strings.Contains(err.Error(), "separate directories") {
			t.Fatalf("expected overlapping home error, got %v", err)
		}
		if got, err := os.ReadFile(file); err != nil || string(got) != "fixture" {
			t.Fatal("original fixture was changed")
		}
	}
	check(home)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(home, alias); err == nil {
		check(alias)
	}
}

func TestCodexHomeRepairsSelfLinkOnReuse(t *testing.T) {
	shared, task := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", shared)
	if err := os.WriteFile(filepath.Join(shared, "auth.json"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(task, "auth.json")
	if err := os.Symlink(dst, dst); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := prepareCodexHome(task, testLogger()); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "fixture" {
		t.Fatalf("did not restore the shared fixture: %v", err)
	}
}

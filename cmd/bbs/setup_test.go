package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSetupCommand checks that bbs setup opens the setup screens, and that
// bbs config with no subcommand still opens them, with a deprecation hint.
// The help shows setup first. Without a terminal, the screens stop with an error that names setup.
func TestSetupCommand(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bbs")
	if out, err := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	conf := filepath.Join(dir, "bbs.conf")
	run := func(args ...string) string {
		out, err := exec.Command(exe, args...).CombinedOutput()
		if err == nil {
			t.Errorf("%v: no error without a terminal", args)
		}
		return string(out)
	}

	out := run("-config", conf, "setup")
	if !strings.Contains(out, "setup: the screens want a terminal") || strings.Contains(out, "deprecated") {
		t.Errorf("setup: %q", out)
	}
	out = run("-config", conf, "config")
	if !strings.Contains(out, setupHint) || !strings.Contains(out, "setup: the screens want a terminal") {
		t.Errorf("config: %q", out)
	}
	if out = run("setup"); !strings.Contains(out, "bbs -config FILE setup") {
		t.Errorf("setup without -config: %q", out)
	}
	if out = run("-config", conf, "setup", "extra"); !strings.HasPrefix(out, "usage:\n  bbs -config FILE setup ") {
		t.Errorf("setup extra: %q", out)
	}
	if out = run("-config", conf, "config", "get", "general", "name"); !strings.Contains(out, "no [general]") || strings.Contains(out, "deprecated") {
		t.Errorf("config get: %q", out)
	}
}

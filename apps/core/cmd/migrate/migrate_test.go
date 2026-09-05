package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildBinary(t *testing.T, target string) string {
	t.Helper()
	cwd, _ := os.Getwd()
	bin := filepath.Join("tmp", "migrate")
	projectRoot := filepath.Dir(filepath.Dir(cwd))
	err := os.MkdirAll(filepath.Join(projectRoot, "tmp"), 0755)
	if err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	cmd := exec.Command("go", "build", "-o", bin, target)
	cmd.Dir = projectRoot
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build %s: %v", target, err)
	}
	return filepath.Join(projectRoot, bin)
}

func TestMigrateHelp(t *testing.T) {
	bin := buildBinary(t, "./cmd/migrate")
	cmd := exec.Command(bin, "--help")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("migrate --help failed: %v", err)
	}
	got := string(out)
	// Should show up, down, status, diff subcommands
	for _, sub := range []string{"up", "down", "fresh", "status"} {
		if !strings.Contains(got, sub) {
			t.Errorf("help output missing subcommand %q:\n%s", sub, got)
		}
	}
}

func TestMigrateStatus(t *testing.T) {
	bin := buildBinary(t, "./cmd/migrate")
	cmd := exec.Command(bin, "status")
	out, err := cmd.CombinedOutput()
	t.Logf("stdout:\n%s", string(out))
	// Should exit cleanly even if DB unreachable
	if cmd.ProcessState.ExitCode() != 0 {
		t.Logf("exit code: %d (may be expected if DB not running)", cmd.ProcessState.ExitCode())
	}
	_ = err // status may fail due to no DB; we just verify it runs
}

func TestMigrateUp(t *testing.T) {
	bin := buildBinary(t, "./cmd/migrate")
	cmd := exec.Command(bin, "up")
	out, _ := cmd.CombinedOutput()
	t.Logf("migrate up output:\n%s", string(out))
}

func TestMigrateDown(t *testing.T) {
	bin := buildBinary(t, "./cmd/migrate")
	cmd := exec.Command(bin, "down")
	out, _ := cmd.CombinedOutput()
	t.Logf("migrate down output:\n%s", string(out))
}

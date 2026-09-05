package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildAdminBinary(t *testing.T) string {
	t.Helper()
	cwd, _ := os.Getwd()
	bin := filepath.Join("tmp", "admin")
	projectRoot := filepath.Dir(filepath.Dir(cwd))
	err := os.MkdirAll(filepath.Join(projectRoot, "tmp"), 0755)
	if err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/admin")
	cmd.Dir = projectRoot
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build ./cmd/admin: %v", err)
	}
	return filepath.Join(projectRoot, bin)
}

func TestAdminHelp(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "--help")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("admin --help failed: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "Available Commands") {
		t.Errorf("help output missing expected text:\n%s", got)
	}
}

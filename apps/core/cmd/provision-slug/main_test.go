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
	bin := filepath.Join("tmp", "provision-slug")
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

func TestProvisionSlugHelp(t *testing.T) {
	bin := buildBinary(t, "./cmd/provision-slug")
	cmd := exec.Command(bin, "--help")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("provision-slug --help failed: %v", err)
	}
	got := string(out)
	// Should mention slug flag
	if !strings.Contains(got, "slug") {
		t.Errorf("help output missing expected text 'slug':\n%s", got)
	}
}

func TestProvisionSlugRequiresSlug(t *testing.T) {
	bin := buildBinary(t, "./cmd/provision-slug")
	// Run without --slug flag
	cmd := exec.Command(bin)
	_, err := cmd.CombinedOutput()
	// Should fail due to missing required flag
	if err == nil {
		t.Fatalf("expected error when --slug not provided")
	}
}

func TestProvisionSlugInvalidSlug(t *testing.T) {
	bin := buildBinary(t, "./cmd/provision-slug")

	invalidSlugs := []string{
		"",
		"-invalid",
		"invalid-",
		"_underscore",
		"dot.case",
		"UPPERCASE",
		"invalid slug", // space
		"trailing-",
		"-leading",
	}

	for _, slug := range invalidSlugs {
		t.Run(slug, func(t *testing.T) {
			cmd := exec.Command(bin, "--slug="+slug)
			_, err := cmd.CombinedOutput()
			if err == nil {
				t.Errorf("expected error for invalid slug %q", slug)
			}
		})
	}
}

func TestProvisionSlugValidSlugFormat(t *testing.T) {
	bin := buildBinary(t, "./cmd/provision-slug")

	validSlugs := []string{
		"a",
		"ab",
		"test-slug",
		"tenant-123",
		"my-tenant",
		"a1-b2-c3",
		"alphabetic",
		"123456",
	}

	for _, slug := range validSlugs {
		t.Run(slug, func(t *testing.T) {
			// We just check that validation passes (doesn't exit with validation error)
			// The actual provision will fail due to missing infrastructure,
			// but validation should pass
			cmd := exec.Command(bin, "--slug="+slug)
			out, err := cmd.CombinedOutput()
			outStr := string(out)

			// Should NOT fail with "invalid slug" error
			if strings.Contains(outStr, "invalid slug") {
				t.Errorf("slug %q should be valid but was rejected", slug)
			}
			// Should fail with infrastructure errors (since we're in test env)
			// not with flag/validation errors
			_ = err
		})
	}
}

// ---------------------------------------------------------------------------
// Idempotency tests (validateSlug)
// ---------------------------------------------------------------------------

func TestSlugValidationIdempotent(t *testing.T) {
	// Valid slug should always pass validation
	validSlug := "test-slug-123"
	if err := validateSlug(validSlug); err != nil {
		t.Errorf("validateSlug(%q) failed: %v", validSlug, err)
	}

	// Running validation multiple times should be consistent
	for i := 0; i < 3; i++ {
		if err := validateSlug(validSlug); err != nil {
			t.Errorf("validateSlug(%q) failed on iteration %d: %v", validSlug, i, err)
		}
	}
}

func TestSlugValidationIdempotentHyphen(t *testing.T) {
	// Hyphens are allowed in the middle
	slug := "my-tenant-with-many-hyphens"
	if err := validateSlug(slug); err != nil {
		t.Errorf("validateSlug(%q) failed: %v", slug, err)
	}
}

// ---------------------------------------------------------------------------
// Unit tests for validateSlug
// ---------------------------------------------------------------------------

func TestValidateSlug(t *testing.T) {
	tests := []struct {
		slug    string
		wantErr bool
	}{
		// Valid slugs
		{"a", false},
		{"ab", false},
		{"abc", false},
		{"test-slug", false},
		{"tenant-123", false},
		{"my-tenant", false},
		{"a1-b2-c3", false},
		{"alphabetic", false},
		{"123456", false},
		{"a", false},
		{"abc123-def456", false},

		// Invalid slugs
		{"", true},
		{"-leading", true},
		{"trailing-", true},
		{"_underscore", true},
		{"dot.case", true},
		{"UPPERCASE", true},
		{"invalid slug", true},
		{"slug with spaces", true},
		{"special!char", true},
		{"unicode-slug-日本", true},
	}

	for _, tt := range tests {
		t.Run(tt.slug, func(t *testing.T) {
			err := validateSlug(tt.slug)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateSlug(%q) error = %v, wantErr %v", tt.slug, err, tt.wantErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Test that binary builds successfully
// ---------------------------------------------------------------------------

func TestBinaryBuilds(t *testing.T) {
	bin := buildBinary(t, "./cmd/provision-slug")

	// Verify the binary exists and is executable
	info, err := os.Stat(bin)
	if err != nil {
		t.Fatalf("binary not found at %s: %v", bin, err)
	}
	if info.IsDir() {
		t.Fatalf("binary path %s is a directory", bin)
	}
	if info.Size() == 0 {
		t.Fatalf("binary at %s is empty", bin)
	}
}

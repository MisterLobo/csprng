package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadMigrationsDirectoryMissing verifies that loadMigrations
// surfaces a clear error when the directory does not exist, rather than
// panicking or returning an empty Migrations set that would silently
// report "no pending migrations".
func TestLoadMigrationsDirectoryMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	_, err := loadMigrations(missing)
	if err == nil {
		t.Fatalf("expected error for missing migrations dir, got nil")
	}
	if !strings.Contains(err.Error(), "stat migrations dir") {
		t.Errorf("expected stat-error wrap, got %v", err)
	}
}

// TestLoadMigrationsDirectoryIsFile verifies that loadMigrations rejects
// a path that exists but is not a directory.
func TestLoadMigrationsDirectoryIsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	_, err := loadMigrations(file)
	if err == nil {
		t.Fatalf("expected error when migrations path is a regular file, got nil")
	}
	if !strings.Contains(err.Error(), "is not a directory") {
		t.Errorf("expected not-a-directory error, got %v", err)
	}
}

// TestLoadMigrationsEmptyDirectory verifies that loadMigrations
// succeeds against an empty directory and returns a Migrations set
// that contains no entries (and therefore reports zero applied and
// zero pending). The test does not require a database; loadMigrations
// only reads files.
func TestLoadMigrationsEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	ms, err := loadMigrations(dir)
	if err != nil {
		t.Fatalf("loadMigrations on empty dir: %v", err)
	}
	if got := ms.Sorted(); len(got) != 0 {
		t.Errorf("expected empty migrations, got %d entries", len(got))
	}
}

// TestLoadMigrationsFindsUpAndDown ensures the discovery step picks
// up both halves of a migration pair and registers them under the same
// name. No database connection is required.
func TestLoadMigrationsFindsUpAndDown(t *testing.T) {
	dir := t.TempDir()
	upPath := filepath.Join(dir, "000001_init.up.sql")
	downPath := filepath.Join(dir, "000001_init.down.sql")
	if err := os.WriteFile(upPath, []byte("-- up\nSELECT 1;\n"), 0o600); err != nil {
		t.Fatalf("write up: %v", err)
	}
	if err := os.WriteFile(downPath, []byte("-- down\n"), 0o600); err != nil {
		t.Fatalf("write down: %v", err)
	}
	ms, err := loadMigrations(dir)
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	got := ms.Sorted()
	if len(got) != 1 {
		t.Fatalf("expected 1 migration, got %d", len(got))
	}
	if got[0].Name != "000001" {
		t.Errorf("expected name 000001, got %q", got[0].Name)
	}
	if got[0].Up == nil {
		t.Errorf("expected Up to be registered")
	}
	if got[0].Down == nil {
		t.Errorf("expected Down to be registered")
	}
}

// TestOpenDBRejectsEmptyURL confirms openDB fails fast when no
// DATABASE_URL is configured rather than silently defaulting to a
// production-looking DSN. The function must not perform any network IO
// before returning.
func TestOpenDBRejectsEmptyURL(t *testing.T) {
	db, err := openDB(context.Background(), "")
	if err == nil {
		t.Fatalf("expected error for empty URL, got db=%v", db)
	}
	if !errors.Is(err, err) || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("expected DATABASE_URL error, got %v", err)
	}
	if db != nil {
		t.Errorf("expected nil db on error, got %v", db)
	}
}

// TestMigrationsDirHonouredFromSubcommandFlagsMerged is the TKT-231
// regression pin: the root's persistent --migrations-dir must be visible
// through a subcommand's Flags() after cobra's merge — the old lookup
// through cmd.PersistentFlags() missed it and silently widened scope.
func TestMigrationsDirHonouredFromSubcommandFlagsMerged(t *testing.T) {
	root := newRootCmd()
	up, _, err := root.Find([]string{"up"})
	if err != nil {
		t.Fatalf("find up: %v", err)
	}
	if err := up.ParseFlags([]string{"--migrations-dir", "/tmp/sub-merged"}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	t.Setenv("CSPRNG_MIGRATIONS_DIR", "")
	if got := migrationsDir(up); got != "/tmp/sub-merged" {
		t.Errorf("migrationsDir = %q, want /tmp/sub-merged", got)
	}
}

// TestMigrationsDirPrecedenceFlag verifies that the --migrations-dir
// flag is honoured when set. The flag is declared on the root command
// as a persistent flag, so we set it through PersistentFlags().
func TestMigrationsDirPrecedenceFlag(t *testing.T) {
	cmd := newRootCmd()
	if err := cmd.PersistentFlags().Set("migrations-dir", "/tmp/explicit"); err != nil {
		t.Fatalf("set flag: %v", err)
	}
	// Cobra merges parent persistent flags into Flags() during
	// ParseFlags; replicate that so migrationsDir's Flags() lookup sees it.
	if err := cmd.ParseFlags([]string{}); err != nil {
		t.Fatalf("merge parse: %v", err)
	}
	// Clear any pre-existing env override so the test exercises
	// only the flag path.
	t.Setenv("CSPRNG_MIGRATIONS_DIR", "")
	if got := migrationsDir(cmd); got != "/tmp/explicit" {
		t.Errorf("migrationsDir = %q, want /tmp/explicit", got)
	}
}

// TestMigrationsDirEnvFallback verifies that the CSPRNG_MIGRATIONS_DIR
// env var is consulted when the flag is unset.
func TestMigrationsDirEnvFallback(t *testing.T) {
	cmd := newRootCmd()
	if err := cmd.PersistentFlags().Set("migrations-dir", ""); err != nil {
		t.Fatalf("set flag: %v", err)
	}
	if err := cmd.ParseFlags([]string{}); err != nil {
		t.Fatalf("merge parse: %v", err)
	}
	t.Setenv("CSPRNG_MIGRATIONS_DIR", "/tmp/from-env")
	if got := migrationsDir(cmd); got != "/tmp/from-env" {
		t.Errorf("migrationsDir = %q, want /tmp/from-env", got)
	}
}

// TestMigrationsDirDefault verifies that, with neither flag nor env
// override set, migrationsDir returns the default directory. We do not
// assert a path string because the default is working-directory-relative
// — we only assert that it is non-empty.
func TestMigrationsDirDefault(t *testing.T) {
	cmd := newRootCmd()
	if err := cmd.PersistentFlags().Set("migrations-dir", ""); err != nil {
		t.Fatalf("set flag: %v", err)
	}
	if err := cmd.ParseFlags([]string{}); err != nil {
		t.Fatalf("merge parse: %v", err)
	}
	t.Setenv("CSPRNG_MIGRATIONS_DIR", "")
	if got := migrationsDir(cmd); got == "" {
		t.Errorf("migrationsDir returned empty default")
	}
}

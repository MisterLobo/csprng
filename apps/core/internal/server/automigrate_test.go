package server

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	// Register the "pgx" database/sql driver for the non-connecting stub
	// DB used below (sql.Open dials nothing; no live DB required).
	_ "github.com/jackc/pgx/v5/stdlib"
)

// TKT-086: dev AutoMigrate must never write *_auto.{up,down}.sql into the
// source tree. These tests are hermetic: temp-dir semantics plus
// option-wiring assertions, no live DB (sql.Open + NewAutoMigrator
// construction perform no I/O).

// packageSourceDir returns the on-disk directory of this package's source
// (the tree the bun default would pollute when no directory is set).
func packageSourceDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller must resolve the test file")
	return filepath.Dir(file)
}

func TestNewAutoMigrateTempDirIsEphemeral(t *testing.T) {
	srcDir := packageSourceDir(t)

	dir, cleanup, err := newAutoMigrateTempDir()
	require.NoError(t, err)
	require.NotEmpty(t, dir)

	// Lives under the OS temp root, never in the source tree.
	require.True(t, strings.HasPrefix(dir, os.TempDir()),
		"automigrate dir %q must live under %q", dir, os.TempDir())
	require.NotEqual(t, srcDir, dir)
	rel, err := filepath.Rel(srcDir, dir)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(rel, ".."),
		"automigrate dir %q must be outside the source tree %q", dir, srcDir)

	// Exists and is a directory at creation time.
	fi, err := os.Stat(dir)
	require.NoError(t, err)
	require.True(t, fi.IsDir())

	// Best-effort cleanup removes it; double-cleanup is safe.
	cleanup()
	_, err = os.Stat(dir)
	require.True(t, os.IsNotExist(err), "cleanup must remove the temp dir")
	cleanup()
}

func TestAutoMigratorOptionsTargetTempDir(t *testing.T) {
	srcDir := packageSourceDir(t)

	dir, cleanup, err := newAutoMigrateTempDir()
	require.NoError(t, err)
	defer cleanup()

	// Stub bun.DB with no live connection: sql.Open("pgx", ...) does not
	// dial; NewAutoMigrator only inspects dialect/models at construction.
	sqldb, err := sql.Open("pgx", "postgres://localhost:1/postgres?sslmode=disable")
	require.NoError(t, err)
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	am, err := migrate.NewAutoMigrator(db, autoMigratorOptions(dir)...)
	require.NoError(t, err, "option construction must not require a live DB")
	require.NotNil(t, am)

	// Prove the directory wiring: pull the AutoMigrator's private
	// migrationsOpts, apply them to a Migrations the way
	// createSQLMigrations does (NewMigrations(am.migrationsOpts...)),
	// and assert the explicit directory is our temp dir — not the
	// bun source-dir default. Field names pinned to bun v1.2.18
	// (migrate/auto.go, migrate/migrations.go); a bun upgrade that
	// renames them fails loudly here, which is the intended canary.
	got := automigratorExplicitDir(t, am)
	require.Equal(t, dir, got)
	require.NotEqual(t, srcDir, got)
}

// automigratorExplicitDir extracts the migrations directory an
// AutoMigrator would write generated SQL files to, by replaying its
// migrationsOpts onto a Migrations and reading explicitDirectory.
func automigratorExplicitDir(t *testing.T, am *migrate.AutoMigrator) string {
	t.Helper()

	av := reflect.ValueOf(am).Elem().FieldByName("migrationsOpts")
	require.True(t, av.IsValid(),
		"AutoMigrator.migrationsOpts missing — bun upgrade changed internals?")
	require.True(t, av.Len() > 0,
		"autoMigratorOptions must set a migrations directory (WithMigrationsDirectoryAuto)")
	migOpts, ok := reflect.NewAt(av.Type(), unsafe.Pointer(av.UnsafeAddr())).
		Elem().Interface().([]migrate.MigrationsOption)
	require.True(t, ok, "migrationsOpts must be []migrate.MigrationsOption")

	ms := migrate.NewMigrations(migOpts...)
	dv := reflect.ValueOf(ms).Elem().FieldByName("explicitDirectory")
	require.True(t, dv.IsValid(),
		"Migrations.explicitDirectory missing — bun upgrade changed internals?")
	got, ok := reflect.NewAt(dv.Type(), unsafe.Pointer(dv.UnsafeAddr())).
		Elem().Interface().(string)
	require.True(t, ok, "explicitDirectory must be a string")
	require.NotEmpty(t, got, "explicit directory must be set (never the source-dir default)")
	return got
}

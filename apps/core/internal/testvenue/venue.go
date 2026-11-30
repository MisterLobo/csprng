// Package testvenue derives fixed per-package database venues on the
// shared scratch pgtest pod (TKT-267), so venue-coupled Go suites stop
// sharing one csprngtest database.
//
// Contract: each suite gets a fixed per-package database whose name is a
// pure function of the suite's package identifier (greppable, no
// name-minting machinery). Suites derive their DSN from the venue base
// URL via DSNForPackage and reset determinism at start via
// MustDropAndRecreate (drop-at-start). Fresh databases inherit vector+age
// from template1 (see infrastructure/kustomize/infra/pgtest/ext-init.sql),
// so no per-suite extension install is needed.
//
// Provision dependency: creating databases needs the narrow CREATEDB grant
// on the test role (TKT-267 Decision log — picked over init-pre-created
// OWNER because database-granularity drop-at-start requires CREATE
// DATABASE, which requires CREATEDB or superuser, and superuser is
// untouchable). Until that grant rides the initdb-branch on the
// coordinated recycle, MustDropAndRecreate refuses loudly instead of
// silently running on the shared database.
//
// Serial-per-package caveat (TKT-267 Risks): fixed names collide by
// construction under concurrent same-package runs — drop-at-start in one
// runner wipes the other's state. Parallel same-package execution is
// explicitly unsupported.
package testvenue

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// dbNamePrefix namespaces every derived database so a per-package venue
// is greppable and can never collide with the shared csprngtest database
// or the maintenance postgres database.
const dbNamePrefix = "csprngtest_"

// maxDBNameLen is the PostgreSQL identifier limit (NAMEDATALEN-1).
const maxDBNameLen = 63

// dropRecreateTimeout bounds the maintenance-handle statements so a wedged
// venue fails the suite instead of hanging it.
const dropRecreateTimeout = 30 * time.Second

// dbNameForPackage maps a suite package identifier (e.g. "db",
// "booking", "internal/s5split") to its fixed database name. Lowercase
// alphanumerics survive; every other rune becomes an underscore, so the
// result is always a safe unquoted identifier and quoting at the call
// site is belt-and-braces. The dbNamePrefix guarantees a leading letter.
func dbNameForPackage(pkg string) (string, error) {
	if strings.TrimSpace(pkg) == "" {
		return "", fmt.Errorf("testvenue: package identifier is empty (a fixed per-package name is required)")
	}
	var b strings.Builder
	for _, r := range strings.ToLower(pkg) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	// The suffix carries the package identifier's own characters only; a
	// prefix that survives no alphanumeric at all (e.g. "///") sanitizes to
	// nothing and must be refused rather than silently naming a database
	// that shares the prefix with every real per-package venue.
	suffix := strings.TrimRight(b.String(), "_")
	if suffix == "" {
		return "", fmt.Errorf("testvenue: package identifier %q sanitizes to nothing (no letter or digit)", pkg)
	}
	name := dbNamePrefix + suffix
	if len(name) > maxDBNameLen {
		name = strings.TrimRight(name[:maxDBNameLen], "_")
	}
	return name, nil
}

// DSNForPackage derives the per-package DSN from the venue base URL by
// replacing only the database path segment. Userinfo, host, port, and
// query parameters (sslmode, GUC presets) survive untouched, so a derived
// DSN carries the same credentials and session posture as the base venue.
func DSNForPackage(baseDSN, pkg string) (string, error) {
	name, err := dbNameForPackage(pkg)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(baseDSN)
	if err != nil {
		return "", fmt.Errorf("testvenue: base DSN is not a parseable URL: %w", err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", fmt.Errorf("testvenue: base DSN has scheme %q (a postgres URL is required)", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("testvenue: base DSN has no host (%s)", redactDSN(baseDSN))
	}
	u.Path = "/" + name
	return u.String(), nil
}

// MustDropAndRecreate drops the suite's per-package database if it exists
// and recreates it empty from template1 — which carries vector+age via
// the initdb-branch seeding — then returns the derived DSN the suite runs
// against. Drop-at-start is what makes reruns deterministic: no rows,
// no latch, and no poison survive from a previous run.
//
// The statements run on a maintenance handle against the postgres
// database on the same authority (same credentials, same host), never on
// the target itself, so DROP DATABASE cannot trip on our own connection.
// Anything that goes wrong is t.Fatalf — fail-loud, never a silent
// fallback to the shared database. A database in use by a concurrent
// same-package runner fails here, which is the serial-per-package caveat
// enforced rather than documented-away.
func MustDropAndRecreate(t *testing.T, baseDSN, pkg string) string {
	t.Helper()
	name, err := dbNameForPackage(pkg)
	if err != nil {
		t.Fatalf("testvenue: %v", err)
	}
	target, err := DSNForPackage(baseDSN, pkg)
	if err != nil {
		t.Fatalf("testvenue: %v", err)
	}
	mu, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("testvenue: base DSN is not a parseable URL: %v", err)
	}
	mu.Path = "/postgres"
	admin, err := sql.Open("pgx", mu.String())
	if err != nil {
		t.Fatalf("testvenue: open maintenance handle (%s): %v", redactDSN(mu.String()), err)
	}
	defer func() { _ = admin.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), dropRecreateTimeout)
	defer cancel()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("testvenue: ping the venue (%s): %v — probe 15432 first; a closed port means the pgtest pod is not scheduled, never fall back to 5432", redactDSN(mu.String()), err)
	}
	// quoteIdent is belt-and-braces: dbNameForPackage already restricts
	// to [a-z0-9_], but identifiers must never be interpolated raw.
	if _, err := admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+quoteIdent(name)); err != nil {
		t.Fatalf("testvenue: drop database %s: %v (a database held open by a concurrent same-package runner fails here — serial-per-package only)", name, err)
	}
	// TEMPLATE template1 is the default, stated explicitly so the
	// extension-inheritance contract (vector+age seeded at initdb) is
	// visible at the creation site. Owner defaults to the executing
	// (NOSUPERUSER, NOBYPASSRLS) test role — RLS posture intact.
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+quoteIdent(name)+` TEMPLATE template1`); err != nil {
		t.Fatalf("testvenue: create database %s from template1: %v — the narrow CREATEDB grant (TKT-267 provision pick) must have ridden initdb on the coordinated recycle; without it creation refuses here, loudly", name, err)
	}
	return target
}

// quoteIdent renders a safe double-quoted identifier.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// redactDSN strips the password before a DSN reaches a failure message —
// diagnostics name the host and database, never the secret.
func redactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	if u.User != nil {
		if _, hasPassword := u.User.Password(); hasPassword {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

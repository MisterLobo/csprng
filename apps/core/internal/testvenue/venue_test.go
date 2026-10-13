// Hermetic tests for the per-package venue helper (TKT-267). Every test
// here is a pure function over strings — no live database, no venue, no
// port. The one live test (TestMustDropAndRecreateLive) skips unless the
// named opt-in is armed; it runs against the scratch venue on a later
// pass and is recorded as a follow-up in the ticket.
package testvenue

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestDBNameForPackage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pkg  string
		want string
	}{
		{"db", "csprngtest_db"},
		{"booking", "csprngtest_booking"},
		{"s5split", "csprngtest_s5split"},
		{"graph", "csprngtest_graph"},
		// Path-style identifiers sanitize the separator away.
		{"internal/db", "csprngtest_internal_db"},
		// Uppercase lowers; dots and dashes become underscores.
		{"S5Campaign", "csprngtest_s5campaign"},
		{"my-suite.v2", "csprngtest_my_suite_v2"},
	}
	for _, c := range cases {
		if got, err := dbNameForPackage(c.pkg); err != nil || got != c.want {
			t.Errorf("dbNameForPackage(%q) = %q, %v; want %q, nil", c.pkg, got, err, c.want)
		}
	}
}

func TestDBNameForPackageRejects(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"", "   ", "///", "..."} {
		if got, err := dbNameForPackage(pkg); err == nil {
			t.Errorf("dbNameForPackage(%q) = %q, nil; want an error", pkg, got)
		}
	}
}

func TestDBNameForPackageBoundsLength(t *testing.T) {
	t.Parallel()
	got, err := dbNameForPackage(strings.Repeat("a", 200))
	if err != nil {
		t.Fatalf("dbNameForPackage(long) error: %v", err)
	}
	if len(got) > maxDBNameLen {
		t.Errorf("dbNameForPackage(long) = %q (%d chars); want at most %d", got, len(got), maxDBNameLen)
	}
	if !strings.HasPrefix(got, dbNamePrefix) {
		t.Errorf("dbNameForPackage(long) = %q; want prefix %q preserved", got, dbNamePrefix)
	}
}

func TestDSNForPackage(t *testing.T) {
	t.Parallel()
	base := "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"
	got, err := DSNForPackage(base, "db")
	if err != nil {
		t.Fatalf("DSNForPackage error: %v", err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("derived DSN is not a URL: %v", err)
	}
	if u.Path != "/csprngtest_db" {
		t.Errorf("derived path = %q; want %q", u.Path, "/csprngtest_db")
	}
	if u.Host != "localhost:15432" {
		t.Errorf("derived host = %q; want the base authority untouched", u.Host)
	}
	if pw, _ := u.User.Password(); pw != "csprng-dev" {
		t.Errorf("derived DSN lost its credentials")
	}
	if u.Query().Get("sslmode") != "disable" {
		t.Errorf("derived DSN lost its query parameters: %q", u.RawQuery)
	}
}

func TestDSNForPackageDeterministicAndDistinct(t *testing.T) {
	t.Parallel()
	base := "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"
	a1, err1 := DSNForPackage(base, "booking")
	a2, err2 := DSNForPackage(base, "booking")
	b, err3 := DSNForPackage(base, "graph")
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("DSNForPackage errors: %v %v %v", err1, err2, err3)
	}
	if a1 != a2 {
		t.Errorf("same package derived two DSNs (%q vs %q); names must be fixed", a1, a2)
	}
	if a1 == b {
		t.Errorf("booking and graph derived the same DSN (%q); suites must not share", a1)
	}
	if strings.Contains(a1, "/csprngtest?") || strings.Contains(a1, "/csprngtest&") || strings.HasSuffix(a1, "/csprngtest") {
		t.Errorf("derived DSN still names the shared database: %q", a1)
	}
}

func TestDSNForPackageRejects(t *testing.T) {
	t.Parallel()
	base := "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"
	cases := []struct {
		name string
		dsn  string
		pkg  string
	}{
		{"empty package", base, ""},
		{"non-postgres scheme", "mysql://localhost:3306/csprngtest", "db"},
		{"missing host", "postgres:///csprngtest?sslmode=disable", "db"},
	}
	for _, c := range cases {
		if got, err := DSNForPackage(c.dsn, c.pkg); err == nil {
			t.Errorf("%s: DSNForPackage = %q, nil; want an error", c.name, got)
		}
	}
}

// TestMustDropAndRecreateLive is the one venue-needing test: it drops and
// recreates a scratch per-package database on the shared pod. It skips
// unless CSPRNG_TESTVENUE_LIVE=1 is armed with the venue base URL in
// CSPRNG_RLS_TEST_DATABASE_URL — file-content-only lanes (TKT-267 build)
// never run it; the venue run is a ticket follow-up. It uses a
// throwaway package identifier so it can never collide with a real suite.
func TestMustDropAndRecreateLive(t *testing.T) {
	if os.Getenv("CSPRNG_TESTVENUE_LIVE") != "1" {
		t.Skipf("live venue test — arm CSPRNG_TESTVENUE_LIVE=1 with CSPRNG_RLS_TEST_DATABASE_URL naming the 15432 scratch venue to run it (TKT-267 follow-up; never 5432)")
	}
	base, set := os.LookupEnv("CSPRNG_RLS_TEST_DATABASE_URL")
	if !set {
		t.Fatalf("CSPRNG_TESTVENUE_LIVE=1 but CSPRNG_RLS_TEST_DATABASE_URL is not set — refusing to run without a named scratch venue")
	}
	dsn := MustDropAndRecreate(t, base, "testvenue-probe")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("derived DSN is not a URL: %v", err)
	}
	if u.Path != "/csprngtest_testvenue_probe" {
		t.Errorf("derived path = %q; want the fixed probe name", u.Path)
	}
	// Determinism proof: a second drop-at-start over the same name returns
	// the same DSN instead of failing on the existing database.
	again := MustDropAndRecreate(t, base, "testvenue-probe")
	if again != dsn {
		t.Errorf("second drop-at-start = %q; want the same DSN %q", again, dsn)
	}
}

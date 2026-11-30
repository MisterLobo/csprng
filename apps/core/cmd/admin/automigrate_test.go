package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// TestAdminTenantAutomigrateRegistered pins the AC1 surface: the
// command exists under tenant, its help lists the flags, and tenant
// --help names automigrate.
func TestAdminTenantAutomigrateRegistered(t *testing.T) {
	root := newRootCmd()
	tenantCmd, _, err := root.Find([]string{"tenant"})
	require.NoError(t, err)
	require.NotNil(t, tenantCmd)
	var cmd *cobra.Command
	for _, c := range tenantCmd.Commands() {
		if c.Name() == "automigrate" {
			cmd = c
			break
		}
	}
	require.NotNil(t, cmd, "tenant automigrate must be registered")

	for _, flag := range []string{"slug", "dry-run", "allow-prod"} {
		require.NotNil(t, cmd.Flags().Lookup(flag), "help must list --%s", flag)
		require.Contains(t, cmd.Long, "--"+flag, "Long must document --%s", flag)
	}

	var out strings.Builder
	tenantCmd.SetOut(&out)
	tenantCmd.SetErr(&out)
	require.NoError(t, tenantCmd.Help())
	require.Contains(t, out.String(), "automigrate", "tenant --help must list automigrate")
}

// TestAdminTenantAutomigrateMissingSlug pins the AC2 validation:
// missing --slug is a usage error before any DB dial (no live DB).
func TestAdminTenantAutomigrateMissingSlug(t *testing.T) {
	err := validateAutoMigrateOptions(autoMigrateOptions{slug: ""})
	require.Error(t, err)
	require.Contains(t, err.Error(), "--slug")
}

// TestAdminTenantAutomigrateInvalidSlug pins the slug validation:
// malformed slugs are rejected by models.ValidateTenantID before
// dialling (no live DB).
func TestAdminTenantAutomigrateInvalidSlug(t *testing.T) {
	for _, slug := range []string{"UPPERCASE", "-leading", "trailing-", "has space", "under_score"} {
		err := validateAutoMigrateOptions(autoMigrateOptions{slug: slug})
		require.Error(t, err, "slug %q must be rejected", slug)
		require.Contains(t, err.Error(), "--slug", "slug %q", slug)
	}
	err := validateAutoMigrateOptions(autoMigrateOptions{slug: "acme"})
	require.NoError(t, err)
}

// TestAdminTenantAutomigrateProdGuard pins the AC3 refusal:
// ENV=production without --allow-prod is refused; with the flag it
// proceeds, and non-production always proceeds (no live DB).
func TestAdminTenantAutomigrateProdGuard(t *testing.T) {
	err := guardAutoMigrateDeployEnv("production", false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "production")
	require.Contains(t, err.Error(), "--allow-prod")

	require.NoError(t, guardAutoMigrateDeployEnv("production", true))
	require.NoError(t, guardAutoMigrateDeployEnv("development", false))
	require.NoError(t, guardAutoMigrateDeployEnv("development", true))
}

// TestAdminTenantAutomigrateMissingSlugExitCode pins the AC2 binary
// surface: the built admin binary with no --slug exits 2 (usage
// error) and names --slug on stderr.
func TestAdminTenantAutomigrateMissingSlugExitCode(t *testing.T) {
	bin := buildAdminBinary(t)
	cmd := exec.Command(bin, "tenant", "automigrate")
	cmd.Env = append(os.Environ(), "DATABASE_URL=postgres://csprng:***@127.0.0.1:1/csprng?connect_timeout=2")
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "expected non-zero exit without --slug")
	exitErr, ok := err.(*exec.ExitError)
	require.True(t, ok, "expected ExitError, got %T: %v", err, err)
	require.Equal(t, 2, exitErr.ExitCode(), "missing --slug must exit 2 (usage error)")
	require.Contains(t, string(out), "--slug", "stderr must mention --slug:\n%s", out)
}

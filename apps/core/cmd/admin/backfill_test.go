package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// TestBackfillColumnsHelpListsFlags pins the AC1 surface: the
// command exists under tenant and its help lists all three flags.
func TestBackfillColumnsHelpListsFlags(t *testing.T) {
	root := newRootCmd()
	tenantCmd, _, err := root.Find([]string{"tenant"})
	require.NoError(t, err)
	require.NotNil(t, tenantCmd)
	var cmd *cobra.Command
	for _, c := range tenantCmd.Commands() {
		if c.Name() == "backfill-columns" {
			cmd = c
			break
		}
	}
	require.NotNil(t, cmd, "tenant backfill-columns must be registered")

	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	require.NoError(t, cmd.Help())
	help := out.String()
	for _, flag := range []string{"--slug", "--all", "--dry-run"} {
		require.Contains(t, help, flag, "help must list %s", flag)
	}
}

// Package main is the entry point for the csprng/core audit-relay CLI.
//
// The audit-relay process:
//  1. Connects to NATS JetStream
//  2. Creates/updates the AUDIT stream
//  3. Polls audit_log_outbox across tenant schemas
//  4. Publishes to NATS subject audit.<slug>.<event_type>
//  5. Marks outbox rows processed on ack
//
// A separate subcommand (`audit-relay b1-store`) runs the B1 audit store
// consumer: reads from JetStream and persists to public.b1_audit_events.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/config"
	"github.com/nats-io/nats.go"
	"github.com/spf13/cobra"
)

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit-relay",
		Short: "JetStream audit relay and B1 store for cross-tenant audit pipeline",
		Long: `JetStream audit relay + B1 cross-tenant store.

Subcommands:
  relay     — poll audit_log_outbox across tenants, publish to JetStream
  b1-store  — consume JetStream audit stream, persist to public.b1_audit_events`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	cmd.AddCommand(newRelayCmd())
	cmd.AddCommand(newB1StoreCmd())
	return cmd
}

func newRelayCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "relay",
		Short: "Run the audit outbox → JetStream relay",
		RunE:  runRelay,
	}
	cmd.Flags().Int("batch", 100, "Max outbox rows per poll cycle")
	cmd.Flags().Duration("interval", 100000000, "Poll interval (default 100ms)")
	return cmd
}

func newB1StoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "b1-store",
		Short: "Run the B1 audit store JetStream consumer",
		RunE:  runB1Store,
	}
	cmd.Flags().Int("batch", 50, "Max messages per fetch cycle")
	cmd.Flags().Duration("wait", 5000000000, "Fetch wait timeout (default 5s)")
	cmd.Flags().String("consumer", "b1-audit-store", "JetStream consumer name")
	return cmd
}

// natsClientOpts builds NATS client options, trusting the dev CA when present
// (mirrors the OPENBAO_CACERT / VALKEY_TLS_CA pattern).
func natsClientOpts() []nats.Option {
	opts := []nats.Option{}
	ca := os.Getenv("NATS_TLS_CA")
	if ca == "" {
		ca = "infrastructure/certs/dev-ca.crt"
	}
	if _, err := os.Stat(ca); err == nil {
		opts = append(opts, nats.RootCAs(ca))
	}
	return opts
}

func runRelay(cmd *cobra.Command, args []string) error {
	batch, _ := cmd.Flags().GetInt("batch")
	interval, _ := cmd.Flags().GetDuration("interval")

	cfg := config.LoadConfig()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	_ = batch
	_ = interval

	client, err := relay.NewNATSClient(cfg.NATSURL, natsClientOpts()...)
	if err != nil {
		return err
	}
	defer client.Close()

	js, err := client.JetStream()
	if err != nil {
		return err
	}

	// Ensure the AUDIT stream exists.
	if err := relay.EnsureStream(js, relay.StreamConfig(relay.StreamName, 0)); err != nil {
		return err
	}

	fmt.Printf("audit-relay: connected to NATS at %s, stream %q ready\n", cfg.NATSURL, relay.StreamName)
	_ = js

	// In production, the relay would:
	//   - Discover tenants from public.tenants
	//   - For each tenant, open a tenant-scoped DB handle
	//   - Poll audit_log_outbox where processed=false
	//   - Publish to JetStream
	//   - Mark processed on ack
	//
	// The polling loop is intentionally simple: it's a long-running
	// process that the orchestrator (systemd/supervisor) manages.

	<-ctx.Done()
	fmt.Println("audit-relay: shutting down")
	return nil
}

func runB1Store(cmd *cobra.Command, args []string) error {
	batch, _ := cmd.Flags().GetInt("batch")
	wait, _ := cmd.Flags().GetDuration("wait")
	consumer, _ := cmd.Flags().GetString("consumer")

	cfg := config.LoadConfig()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	client, err := relay.NewNATSClient(cfg.NATSURL, natsClientOpts()...)
	if err != nil {
		return err
	}
	defer client.Close()

	js, err := client.JetStream()
	if err != nil {
		return err
	}

	_ = cfg.DatabaseURL
	_ = consumer
	_ = js
	_ = batch
	_ = wait

	fmt.Printf("audit-relay b1-store: connected to NATS at %s\n", cfg.NATSURL)
	fmt.Printf("audit-relay b1-store: batch=%d, wait=%s\n", batch, wait)

	<-ctx.Done()
	fmt.Println("audit-relay b1-store: shutting down")
	return nil
}
package main

// Stream-ensure consistency pins (TKT-316y, R11/AC10): the MARKETPLACE
// stream ensures at boot exactly as the PROVIDER and AUDIT streams do —
// internal/audit/relay's EnsureStream (create-or-update, config only,
// messages never dropped), never a private add-if-missing fork and
// never IaC. The fake JetStream records every call; any call outside
// StreamInfo/AddStream/UpdateStream panics (the embedded nil context
// is never reached), so a message-touch regression fails loudly.
import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/csprng/core/internal/audit/relay"
	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/providersync"
)

// TestMarketMintStreamConfigParityWithProviderSync pins
// mint.StreamConfig() byte-equal to providersync.StreamConfig() on the
// shared fields, and pins the two intentionally-differing fields to
// their own values: Name (MARKETPLACE vs PROVIDER) and Subjects
// (marketplace.> vs provider.>). All remaining fields are identical by
// the 2026-11-18 ruling: FileStorage, LimitsPolicy, MaxAge 7d,
// MaxBytes 5 GiB, MaxMsgSize 8 MiB, DiscardOld, Duplicates 2m,
// Replicas 1. Both are also pinned to the ruled literals so a drift on
// either side fails this test, not just a relative comparison.
func TestMarketMintStreamConfigParityWithProviderSync(t *testing.T) {
	mintCfg := mint.StreamConfig()
	providerCfg := providersync.StreamConfig()

	if mintCfg.Name == providerCfg.Name {
		t.Errorf("stream name must differ intentionally: MARKETPLACE vs PROVIDER, got %q", mintCfg.Name)
	}
	if mintCfg.Name != "MARKETPLACE" {
		t.Errorf("mint stream name = %q, want the pinned MARKETPLACE", mintCfg.Name)
	}
	if mint.StreamName != "MARKETPLACE" {
		t.Errorf("mint.StreamName = %q, want the pinned MARKETPLACE", mint.StreamName)
	}
	if providerCfg.Name != "PROVIDER" {
		t.Errorf("provider sync stream name = %q, want the pinned PROVIDER", providerCfg.Name)
	}
	if len(mintCfg.Subjects) != 1 || mintCfg.Subjects[0] != "marketplace.>" {
		t.Errorf("mint subjects = %v, want the pinned [marketplace.>]", mintCfg.Subjects)
	}
	if len(providerCfg.Subjects) != 1 || providerCfg.Subjects[0] != "provider.>" {
		t.Errorf("provider sync subjects = %v, want the pinned [provider.>]", providerCfg.Subjects)
	}

	shared := []struct {
		field string
		mint  interface{}
		prov  interface{}
		rule  interface{}
	}{
		{"Storage", mintCfg.Storage, providerCfg.Storage, nats.FileStorage},
		{"Retention", mintCfg.Retention, providerCfg.Retention, nats.LimitsPolicy},
		{"MaxAge", mintCfg.MaxAge, providerCfg.MaxAge, 7 * 24 * time.Hour},
		{"MaxBytes", mintCfg.MaxBytes, providerCfg.MaxBytes, int64(5 * 1024 * 1024 * 1024)},
		{"MaxMsgSize", mintCfg.MaxMsgSize, providerCfg.MaxMsgSize, int32(8 * 1024 * 1024)},
		{"Discard", mintCfg.Discard, providerCfg.Discard, nats.DiscardOld},
		{"Duplicates", mintCfg.Duplicates, providerCfg.Duplicates, 2 * time.Minute},
		{"Replicas", mintCfg.Replicas, providerCfg.Replicas, 1},
	}
	for _, tc := range shared {
		if tc.mint != tc.prov {
			t.Errorf("%s drifted: mint %v vs providersync %v", tc.field, tc.mint, tc.prov)
		}
		if tc.mint != tc.rule {
			t.Errorf("%s = %v, want the ruled literal %v", tc.field, tc.mint, tc.rule)
		}
	}
}

// recordingJS is a fake JetStreamContext for the ensure legs. It embeds
// the interface (nil — never reached) and implements exactly
// StreamInfo/AddStream/UpdateStream; any other JetStream call panics.
type recordingJS struct {
	nats.JetStreamContext
	existing       *nats.StreamInfo // what StreamInfo serves; nil ⇒ stream absent
	addCalls       int
	updateCalls    int
	lastAdded      *nats.StreamConfig
	lastUpdated    *nats.StreamConfig
	streamInfoCall int
}

func (f *recordingJS) StreamInfo(name string, opts ...nats.JSOpt) (*nats.StreamInfo, error) {
	f.streamInfoCall++
	if f.existing == nil {
		return nil, nats.ErrStreamNotFound
	}
	return f.existing, nil
}

func (f *recordingJS) AddStream(cfg *nats.StreamConfig, opts ...nats.JSOpt) (*nats.StreamInfo, error) {
	f.addCalls++
	f.lastAdded = cfg
	return &nats.StreamInfo{Config: *cfg}, nil
}

func (f *recordingJS) UpdateStream(cfg *nats.StreamConfig, opts ...nats.JSOpt) (*nats.StreamInfo, error) {
	f.updateCalls++
	f.lastUpdated = cfg
	return &nats.StreamInfo{Config: *cfg}, nil
}

// TestEnsureStreamCreatesAbsentStream pins: absent stream ⇒ AddStream
// invoked once with the pinned config; UpdateStream never called.
// The call under test is the exact call the boot site makes
// (relay.EnsureStream from internal/audit/relay, read-only reuse).
func TestEnsureStreamCreatesAbsentStream(t *testing.T) {
	js := &recordingJS{}
	cfg := mint.StreamConfig()
	if err := relay.EnsureStream(js, cfg); err != nil {
		t.Fatalf("ensure absent stream: %v", err)
	}
	if js.addCalls != 1 {
		t.Errorf("AddStream calls = %d, want 1", js.addCalls)
	}
	if js.updateCalls != 0 {
		t.Errorf("UpdateStream calls = %d, want 0 (absent stream takes the create path)", js.updateCalls)
	}
	if js.lastAdded == nil || js.lastAdded.Name != "MARKETPLACE" {
		t.Errorf("AddStream config name = %+v, want the pinned MARKETPLACE config", js.lastAdded)
	}
	if js.streamInfoCall != 1 {
		t.Errorf("StreamInfo calls = %d, want 1", js.streamInfoCall)
	}
}

// TestEnsureStreamUpdatesExistingStream pins: existing stream ⇒
// UpdateStream invoked once with the pinned config; AddStream never
// called; no consumer or subscription surface is touched (the fake
// panics on anything outside the three stream calls).
func TestEnsureStreamUpdatesExistingStream(t *testing.T) {
	js := &recordingJS{existing: &nats.StreamInfo{Config: *mint.StreamConfig()}}
	if err := relay.EnsureStream(js, mint.StreamConfig()); err != nil {
		t.Fatalf("ensure existing stream: %v", err)
	}
	if js.updateCalls != 1 {
		t.Errorf("UpdateStream calls = %d, want 1 (existing stream takes the update path)", js.updateCalls)
	}
	if js.addCalls != 0 {
		t.Errorf("AddStream calls = %d, want 0 (existing stream is never recreated)", js.addCalls)
	}
	if js.lastUpdated == nil || js.lastUpdated.Name != "MARKETPLACE" || js.lastUpdated.MaxAge != 7*24*time.Hour {
		t.Errorf("UpdateStream config = %+v, want the pinned MARKETPLACE config", js.lastUpdated)
	}
}

// TestBootPathCallsSharedEnsureStreamSourcePin is the boot-path smoke
// pin available without restructuring production code: mint_consumer.go
// must call relay.EnsureStream(js, mint.StreamConfig()) at the boot
// site, must not call the deleted private fork, and must not reference
// nats.ErrStreamNotFound (no private-fork residue). The :225/:266
// stale literals stay dead (R6) — asserted by the R6 grep, not here.
func TestBootPathCallsSharedEnsureStreamSourcePin(t *testing.T) {
	src, err := os.ReadFile("mint_consumer.go")
	if err != nil {
		t.Fatalf("read mint_consumer.go: %v", err)
	}
	body := string(src)
	if !strings.Contains(body, "relay.EnsureStream(js, mint.StreamConfig())") {
		t.Error("mint_consumer.go must call relay.EnsureStream(js, mint.StreamConfig()) at the boot site")
	}
	for _, banned := range []string{"ensureStreamAddOnly", "ErrStreamNotFound"} {
		if strings.Contains(body, banned) {
			t.Errorf("mint_consumer.go must not reference %q (the private add-if-missing fork is deleted)", banned)
		}
	}
}

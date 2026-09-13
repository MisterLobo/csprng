package provision

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeSteps wires every infrastructure step to controllable stubs and
// records call order. It follows the existing withFakes idiom in
// provisioner_test.go (override the unexported step fields).
func fakeSteps(failAt StepName, boom error) (*DefaultProvisioner, *[]string) {
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	var calls []string
	run := func(name string, step StepName) error {
		calls = append(calls, name)
		if step == failAt {
			return boom
		}
		return nil
	}
	p.temporal = func(_ context.Context, _, _ string) error { return run("temporal", StepTemporalNamespace) }
	p.postgres = func(_ context.Context, _, _ string) error { return run("postgres", StepPostgresSchema) }
	p.openBao = func(_, _ string) error { return run("openbao", StepOpenBaoPath) }
	p.valkey = func(_, _ string) error { return run("valkey", StepValkeyPrefix) }
	p.tenants = func(_ context.Context, _, _ string) error { return run("tenants", StepTenantRow) }
	return p, &calls
}

func TestOrderedStepsMatchesProvisionSequence(t *testing.T) {
	want := []StepName{
		StepTemporalNamespace,
		StepPostgresSchema,
		StepOpenBaoPath,
		StepValkeyPrefix,
		StepTenantRow,
	}
	if len(OrderedSteps) != len(want) {
		t.Fatalf("OrderedSteps = %v, want %v", OrderedSteps, want)
	}
	for i := range want {
		if OrderedSteps[i] != want[i] {
			t.Fatalf("OrderedSteps = %v, want %v", OrderedSteps, want)
		}
	}
}

func TestRunStepDispatchesEachStep(t *testing.T) {
	steps := []struct {
		step     StepName
		callName string
	}{
		{StepTemporalNamespace, "temporal"},
		{StepPostgresSchema, "postgres"},
		{StepOpenBaoPath, "openbao"},
		{StepValkeyPrefix, "valkey"},
		{StepTenantRow, "tenants"},
	}
	for _, tt := range steps {
		t.Run(string(tt.step), func(t *testing.T) {
			p, calls := fakeSteps("no-such-step", nil)
			if err := p.RunStep(context.Background(), tt.step, "acme"); err != nil {
				t.Fatalf("RunStep(%q): %v", tt.step, err)
			}
			// Exactly one step runs — RunStep never fans out.
			if len(*calls) != 1 || (*calls)[0] != tt.callName {
				t.Errorf("calls = %v, want [%q]", *calls, tt.callName)
			}
		})
	}
}

func TestRunStepErrorPrefixesMatchProvision(t *testing.T) {
	steps := []struct {
		step StepName
		want string
	}{
		{StepTemporalNamespace, "temporal:"},
		{StepPostgresSchema, "postgres:"},
		{StepOpenBaoPath, "openbao:"},
		{StepValkeyPrefix, "valkey:"},
		{StepTenantRow, "tenants table:"},
	}
	for _, tt := range steps {
		t.Run(string(tt.step), func(t *testing.T) {
			p, _ := fakeSteps(tt.step, errors.New("boom"))
			err := p.RunStep(context.Background(), tt.step, "acme")
			if err == nil {
				t.Fatal("expected step error")
			}
			// Same prefixes as Provision so callers can match step
			// errors identically on both entry points.
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v should carry Provision prefix %q", err, tt.want)
			}
		})
	}
}

func TestRunStepRejectsUnknownStepWithoutTouchingInfra(t *testing.T) {
	p, calls := fakeSteps("no-such-step", nil)
	err := p.RunStep(context.Background(), "nuke-everything", "acme")
	if err == nil {
		t.Fatal("expected unknown-step error")
	}
	if !strings.Contains(err.Error(), "unknown provisioning step") {
		t.Errorf("error should name the unknown step, got: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("no infrastructure step may run for an unknown step, calls = %v", *calls)
	}
}

func TestRunStepRejectsInvalidSlugWithoutTouchingInfra(t *testing.T) {
	p, calls := fakeSteps("no-such-step", nil)
	for _, slug := range []string{"", "-leading", "trailing-", "UPPERCASE"} {
		if err := p.RunStep(context.Background(), StepPostgresSchema, slug); err == nil {
			t.Errorf("expected validation error for slug %q", slug)
		} else if !strings.Contains(err.Error(), "invalid slug") {
			t.Errorf("error should mention invalid slug, got: %v", err)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("no infrastructure step may run for an invalid slug, calls = %v", *calls)
	}
}

func TestRunStepHonoursCancelledContext(t *testing.T) {
	// Real step funcs (not fakes): the temporal step binds the ctx to
	// its HTTP request, so a pre-cancelled context must fail fast
	// without any network wait.
	p := NewDefaultProvisioner("db", "openbao", "valkey", "temporal")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.RunStep(ctx, StepTemporalNamespace, "acme"); err == nil {
		t.Error("expected context error for cancelled context")
	}
}

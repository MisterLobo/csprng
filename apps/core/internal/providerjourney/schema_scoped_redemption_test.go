package providerjourney

// TKT-396: the signed-capability single-use consume must run on a
// tenant-scoped handle. provider_redemption_tokens lives in the tenant
// schema and its SQL is unqualified, so the handle's search_path IS the
// tenancy boundary. These fixtures use the accept-redemption fake SQL
// driver — no DSN, no service, no infra.

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// schemaScopedOpener records every schema it was asked to open and
// hands back a fresh bun handle over the shared fake token store.
type schemaScopedOpener struct {
	store   *acceptFakeStore
	schemas []string
}

func (o *schemaScopedOpener) open(schema string) (*bun.DB, error) {
	o.schemas = append(o.schemas, schema)
	sqldb := sql.OpenDB(acceptFakeDriver{store: o.store})
	return bun.NewDB(sqldb, pgdialect.New()), nil
}

func TestCapabilityConsumeUsesTenantScopedHandle(t *testing.T) {
	tokens := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(tokens, "capability-bare", "tag-tenant", time.Now().Add(time.Hour), nil)
	hash := hashToken("capability-bare")
	opener := &schemaScopedOpener{store: tokens}
	consumer := authz.RedemptionCapabilityConsumer{
		Store: NewSchemaScopedRedemptionTokenStore(opener.open),
	}
	ctx := authz.WithCapabilityConsumeSchema(context.Background(), "tenant_ggwp")

	consumed, err := consumer.Consume(ctx, hash)
	if err != nil {
		t.Fatalf("consume on tenant handle: %v", err)
	}
	if !consumed {
		t.Fatal("first consume = false, want true")
	}
	if len(opener.schemas) != 2 {
		t.Fatalf("opener calls = %d, want 2 (find + consume)", len(opener.schemas))
	}
	for _, schema := range opener.schemas {
		if schema != "tenant_ggwp" {
			t.Fatalf("consume opened schema %q, want tenant_ggwp", schema)
		}
	}
	if at := tokens.tokens[hash].consumedAt; at == nil {
		t.Fatal("token row on the tenant handle was not consumed")
	}

	// Replay reaches the same tenant handle and is refused; it does not
	// open any other schema.
	again, err := consumer.Consume(ctx, hash)
	if err != nil {
		t.Fatalf("replay consume: %v", err)
	}
	if again {
		t.Fatal("replay consume = true, want false")
	}
	if len(opener.schemas) != 3 || opener.schemas[2] != "tenant_ggwp" {
		t.Fatalf("replay opener calls = %v, want one more tenant_ggwp", opener.schemas)
	}
}

func TestCapabilityConsumeFailsClosedWithoutTenantSchema(t *testing.T) {
	tokens := &acceptFakeStore{tokens: map[string]*acceptFakeToken{}}
	seedToken(tokens, "capability-bare", "tag-tenant", time.Now().Add(time.Hour), nil)
	opener := &schemaScopedOpener{store: tokens}
	consumer := authz.RedemptionCapabilityConsumer{
		Store: NewSchemaScopedRedemptionTokenStore(opener.open),
	}

	// No schema on ctx: the store refuses before opening any handle,
	// and the existing token row is left untouched.
	consumed, err := consumer.Consume(context.Background(), hashToken("capability-bare"))
	if err == nil {
		t.Fatal("consume without a tenant schema must fail closed")
	}
	if consumed {
		t.Fatal("consume without a tenant schema returned true")
	}
	if len(opener.schemas) != 0 {
		t.Fatalf("opener called with no schema: %v", opener.schemas)
	}
	if at := tokens.tokens[hashToken("capability-bare")].consumedAt; at != nil {
		t.Fatal("no-schema consume touched the token row")
	}
}

func TestCapabilityConsumeFailsClosedWithoutOpener(t *testing.T) {
	consumer := authz.RedemptionCapabilityConsumer{
		Store: NewSchemaScopedRedemptionTokenStore(nil),
	}
	ctx := authz.WithCapabilityConsumeSchema(context.Background(), "tenant_ggwp")
	consumed, err := consumer.Consume(ctx, hashToken("any-bare-token"))
	if err == nil {
		t.Fatal("consume with no tenant opener must fail closed")
	}
	if consumed {
		t.Fatal("consume with no tenant opener returned true")
	}
}

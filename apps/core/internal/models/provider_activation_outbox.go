package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ProviderActivationOutbox is tenant.provider_activation_outbox —
// transactional outbox for the ProviderActivated event (TKT-331g).
//
// The ADR-040 D4 release transaction (not yet present; owner architect +
// backend-lead) must insert exactly one row here in the SAME transaction
// as the write of providers.status = 'active', with
// ON CONFLICT (provider_id) DO NOTHING. A failed release rolls the row
// back with it, so the event can never fire for an uncommitted
// activation. The provider-sync worker (internal/providersync) drains
// this table per tenant and runs the async embedding + graph sync for
// the one provider — it never blocks or rolls back registration.
//
// UNIQUE(provider_id): one activation sync per provider, ever.
// Re-activation is a no-op — the derived stores are already converged
// and SyncProvider is idempotent — so duplicate delivery collapses at
// insert time instead of queueing a redundant sync.
//
// The columns mirror AuditLogOutbox (models/audit_bun.go) plus the
// dead_letter flag the retry rule needs: at attempts >= 3 the row is
// dead-lettered so a poison provider stops (consumer Term at MaxDeliver).
type ProviderActivationOutbox struct {
	bun.BaseModel `bun:"table:provider_activation_outbox"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	ProviderID    uuid.UUID  `bun:"provider_id,notnull,unique,type:uuid"`
	RoutingTenant string     `bun:"tenant_id,notnull,type:text"`
	EventType     string     `bun:"event_type,notnull,default:'provider.activated',type:text"`
	Payload       []byte     `bun:"payload,notnull,type:jsonb"`
	Attempts      int32      `bun:"attempts,notnull,default:0"`
	LastError     *string    `bun:"last_error,nullzero,type:text"`
	Processed     bool       `bun:"processed,notnull,default:false"`
	ProcessedAt   *time.Time `bun:"processed_at,nullzero"`
	DeadLetter    bool       `bun:"dead_letter,notnull,default:false"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
}

// Ensure ProviderActivationOutbox has the unique constraint on ProviderID
// via a bun:unique tag. Bun renders this inline for pgdialect; the
// migration transcription names it provider_activation_outbox_provider_id_key
// per the 000016 precedent (see 000047 migration header).
func (ProviderActivationOutbox) UniqueConstraints() [][]string {
	return [][]string{{"provider_id"}}
}

package models

import (
	"github.com/uptrace/bun"
	"time"
)

// IdempotencyRecordBun is the Bun-aware model for public.idempotency_records (TKT-084 adapter).
// Mirrors frozen journey.IdempotentRecord; uses Bun tags for DB mapping.
type IdempotencyRecordBun struct {
	bun.BaseModel `bun:"table:idempotency_records"`

	Op        string    `bun:"op,pk,notnull"`
	Key       string    `bun:"key,pk,notnull"`
	Status    int       `bun:"status,notnull"`
	Body      []byte    `bun:"body,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}

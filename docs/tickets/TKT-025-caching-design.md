# Feature: Caching design doc

- **Type:** docs
- **Tags:** architecture, backend
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Create `docs/architecture/caching.md` — caching strategy for the platform: what to cache, where, TTLs, invalidation, and Valkey usage.

## Background / context

Platform has Valkey (Redis-compatible) for caching and session state. Need to document: what data is cached, cache-aside vs write-through patterns, TTL strategy, and invalidation.

## Scope

- Valkey role in the stack
- Cache patterns (cache-aside, write-through)
- What data is cached (availability slots, session state, provider profiles)
- TTL strategy per cache entry type
- Invalidation strategy (TTL expiry, event-driven invalidation)
- Connection pooling

## Plan

1. Write `docs/architecture/caching.md`
2. Commit

## Acceptance criteria

- [x] Doc exists at `docs/architecture/caching.md`
- [x] Covers Valkey role in the stack
- [x] Covers cache patterns (cache-aside, write-through, write-invalidate)
- [x] Covers TTL strategy per data type (slots, profiles, sessions, rate limits, blind indexes)
- [x] Covers invalidation strategy (TTL expiry, event-driven via outbox/NATS)
- [x] Covers connection pooling
- [x] Committed

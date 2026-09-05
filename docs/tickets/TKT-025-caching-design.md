# Feature: Caching design doc

- **Type:** docs
- **Tags:** architecture, backend
- **Status:** in-progress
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

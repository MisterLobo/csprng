CREATE TABLE IF NOT EXISTS public.bootstrap_sessions (
    jti TEXT PRIMARY KEY NOT NULL,
    sub TEXT NOT NULL,
    bound_tenant TEXT,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    expiry BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS bootstrap_sessions_sub_idx ON public.bootstrap_sessions (sub);
CREATE INDEX IF NOT EXISTS bootstrap_sessions_expiry_idx ON public.bootstrap_sessions (expiry);

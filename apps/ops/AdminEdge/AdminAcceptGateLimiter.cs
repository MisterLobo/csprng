// AdminAcceptGateLimiter.cs — the accept entry point's rate-limit dimensions
// (TKT-277b ruling R3).
//
// Three dimensions, each origin-scoped (D8 — the accept gate exists only on
// the tenant origin; its partitions embed the origin and never share state
// with the operator origin's edge-limiter partitions):
//   1. per-IP       — partition on (origin, client key): bounds one source
//      flooding the entry point with ANY tokens, including token rotation.
//   2. per-token    — partition on (origin, SHA-256(token)) — NEVER the raw
//      token: bounds a DISTRIBUTED attack against ONE token (many sources
//      presenting the same token share one partition, so the attack is
//      bounded by the token's budget, not the sum of the sources' budgets).
//   3. per-origin   — structural: the gate and its partitions live only on
//      the tenant origin; the operator origin has no accept partitions.
//
// Each dimension carries sustained + burst tiers (TKT-050's landed
// consumer/owner tier shape). Limits are per-ANONYMOUS-SESSION: the entry
// point is unauthenticated, so there is no identity to key on — the
// anonymous caller IS the partition.
//
// The edge-wide limiter (TKT-277a, per client identity across the edge)
// remains a coarse cross-origin backstop; these accept-specific partitions
// layer on top.

using System;
using System.Collections.Concurrent;

namespace CsPrng.Ops.AdminEdge;

/// <summary>
/// In-memory fixed-window limiter for the accept entry point's partitions
/// (TKT-277b). In-memory for this slice behind the same seam shape as the
/// session store; a durable implementation plugs in behind the same
/// interface. Singleton — partition state survives across requests.
/// </summary>
public sealed class AdminAcceptGateLimiter
{
    private readonly AdminAcceptGateOptions _options;
    private readonly ConcurrentDictionary<string, AcceptGatePartition> _partitions = new(StringComparer.Ordinal);

    public AdminAcceptGateLimiter(AdminAcceptGateOptions options)
    {
        _options = options;
    }

    /// <summary>
    /// Charges one request against the partition. Returns null when the
    /// request is within budget; otherwise the Retry-After seconds of the
    /// binding tier's window.
    /// </summary>
    public int? Check(string partitionKey, DateTimeOffset now)
    {
        var partition = _partitions.GetOrAdd(partitionKey, _ => new AcceptGatePartition());
        lock (partition)
        {
            if (now >= partition.SustainedResetAt)
            {
                partition.SustainedCount = 0;
                partition.SustainedResetAt = now + _options.SustainedWindow;
            }
            if (now >= partition.BurstResetAt)
            {
                partition.BurstCount = 0;
                partition.BurstResetAt = now + _options.BurstWindow;
            }

            if (partition.SustainedCount >= _options.SustainedPermitsPerWindow)
            {
                return RetryAfter(partition.SustainedResetAt, now);
            }
            if (partition.BurstCount >= _options.BurstPermitsPerWindow)
            {
                return RetryAfter(partition.BurstResetAt, now);
            }

            partition.SustainedCount++;
            partition.BurstCount++;
            return null;
        }
    }

    private static int RetryAfter(DateTimeOffset resetAt, DateTimeOffset now) =>
        Math.Max(1, (int)Math.Ceiling((resetAt - now).TotalSeconds));

    private sealed class AcceptGatePartition
    {
        public DateTimeOffset SustainedResetAt;
        public long SustainedCount;
        public DateTimeOffset BurstResetAt;
        public long BurstCount;
    }
}

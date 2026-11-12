// OpaqueRegistrationRelay.cs — the OPAQUE start-registration relay seam (TKT-352a / ADR-041 D13.1)
//
// The accept ceremony's first network leg rides ops → Signal as a thin
// frame relay (D13.1): the browser keeps the WASM math end-to-end; ops
// passes the client-produced registration-request bytes to Signal's
// OpaqueAuthService.StartRegistration and streams the response bytes back.
// Ops owns NO domain here: the PAKE bytes are never parsed, stored, or
// logged; Signal remains the only verifier store and authority; the relay
// never consumes the invite token.
//
// Posture mirrors the SignalProxy (SignalProxy.cs): insecure mesh-internal
// channel (mesh-managed mTLS, D6(d)), per-call deadline, code-preserving
// failure translation at the call site (the endpoint renders the ONE
// uniform 503 envelope). The default endpoint target is SIGNAL_GRPC_URL —
// the same env var the Signal proxy reads — with the mesh default
// localhost:50051. Deadline is 5 s, pinned.

using System;
using System.Threading;
using System.Threading.Tasks;
using Csprng.Signal.V1;
using Google.Protobuf;
using Grpc.Core;
using Grpc.Net.Client;
using Microsoft.Extensions.Logging;

namespace CsPrng.Ops.TenantJourney;

/// <summary>Seam for the Signal OpaqueAuthService.StartRegistration relay. The production implementation rides the gen/ OpaqueGrpc stub; tests fake this interface.</summary>
public interface IOpaqueRegistrationRelay
{
    /// <summary>Relays the raw registration-request bytes to Signal and returns the raw registration-response bytes. Throws on any backend failure.</summary>
    Task<byte[]> StartRegistrationAsync(string sub, byte[] registrationRequest, CancellationToken cancellationToken);
}

/// <summary>Upper bound for one OPAQUE start-registration frame (64 KiB, D13): enforced by the relay route before anything is read into memory.</summary>
public static class OpaqueRelayContract
{
    /// <summary>Maximum accepted request-body bytes at the relay (64 KiB).</summary>
    public const int MaxOpaqueFrameBytes = 64 * 1024;

    /// <summary>Deadline for the ops→Signal hop (5 s, pinned).</summary>
    public static readonly TimeSpan Deadline = TimeSpan.FromSeconds(5);
}

/// <summary>Relay options: the Signal target (SIGNAL_GRPC_URL).</summary>
public sealed record OpaqueRelayOptions
{
    /// <summary>Signal gRPC endpoint (default localhost:50051, the mesh default).</summary>
    public required string SignalGrpcUrl { get; init; }

    /// <summary>Builds the options from environment variables with a mesh-internal default.</summary>
    public static OpaqueRelayOptions FromEnvironment() => new()
    {
        SignalGrpcUrl = Environment.GetEnvironmentVariable("SIGNAL_GRPC_URL") ?? "localhost:50051",
    };
}

/// <summary>
/// Production relay: gen/OpaqueGrpc.cs OpaqueAuthServiceClient over the
/// mesh-internal insecure channel (the same posture as SignalProxy.cs).
/// </summary>
public sealed class OpaqueSignalRelay : IOpaqueRegistrationRelay, IDisposable
{
    private readonly GrpcChannel _channel;
    private readonly OpaqueAuthService.OpaqueAuthServiceClient _client;

    public OpaqueSignalRelay(OpaqueRelayOptions options, ILogger<OpaqueSignalRelay> logger)
    {
        logger.LogInformation("Opaque relay target: {Target}", options.SignalGrpcUrl);
        _channel = GrpcChannel.ForAddress($"http://{options.SignalGrpcUrl}");
        _client = new OpaqueAuthService.OpaqueAuthServiceClient(_channel);
    }

    public async Task<byte[]> StartRegistrationAsync(string sub, byte[] registrationRequest, CancellationToken cancellationToken)
    {
        var request = new StartRegistrationRequest
        {
            Sub = sub,
            RegistrationRequest = ByteString.CopyFrom(registrationRequest),
        };
        var callOptions = new CallOptions(
            deadline: DateTime.UtcNow.Add(OpaqueRelayContract.Deadline),
            cancellationToken: cancellationToken);
        var response = await _client.StartRegistrationAsync(request, callOptions);
        return response.RegistrationResponse.ToByteArray();
    }

    public void Dispose() => _channel.Dispose();
}

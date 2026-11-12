// Generic404Fixture.cs — the byte-pinned generic 404-style denial fixture (TKT-352a / ADR-041 D3)
//
// The expected literal bytes the three emitters (handler-compare site,
// MapError remap, [and the middleware allowlist guard]) all emit. Asserted
// byte-equal at every emitter in tests; independent of the production
// consts so the pin is real (a divergence in either side fails a test).

using System.Text;

namespace CsPrng.Ops.Tests.Fixtures;

/// <summary>The pinned generic 404-style denial literal (UTF-8, no BOM).</summary>
public static class Generic404Fixture
{
    /// <summary>Exact body bytes (frozen ErrorEnvelope shape; constant empty request_id).</summary>
    public const string Body = "{\"code\":\"not_found\",\"message\":\"Not found\",\"request_id\":\"\"}";

    /// <summary>Exact content type for the body.</summary>
    public const string ContentType = "application/json";

    /// <summary>UTF-8 (no BOM) bytes of <see cref="Body"/>.</summary>
    public static byte[] BodyBytes => Encoding.UTF8.GetBytes(Body);
}

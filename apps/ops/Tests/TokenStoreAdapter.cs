// TokenStoreAdapter.cs — production adapter tests (TKT-277j)
//
// The adapter polls the Core GetPendingAdminInvites enumeration RPC
// (fake list client here — the bound email arrives only via that RPC
// decrypt surface, never a plaintext DB row: the CLI writes email=''
// in Postgres) at startup + every 5 minutes and registers hashed
// records via IAdminInviteTokenStore.Add.

using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;
using CsPrng.Ops.AdminEdge;
using CsPrng.Ops.TenantJourney;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging.Abstractions;
using Xunit;

namespace CsPrng.Ops.Tests;

/// <summary>Adapter behavior tests, under the <c>TokenStoreAdapter</c> filter.</summary>
public sealed class TokenStoreAdapter
{
    private const string TenantId = "11111111-1111-1111-1111-111111111111";
    private const string Token = "cli-token-abc123";
    private const string BoundEmail = "admin@acme.example";

    private sealed class FakeListClient : IPendingAdminInviteListClient
    {
        private readonly IReadOnlyList<PendingAdminInviteItem> _items;
        public int Calls;
        public FakeListClient(IReadOnlyList<PendingAdminInviteItem> items) => _items = items;
        public Task<IReadOnlyList<PendingAdminInviteItem>> ListPendingAsync(CancellationToken cancellationToken)
        {
            Calls++;
            return Task.FromResult(_items);
        }
    }

    private static PendingAdminInviteItem CliItem(string token = Token, string email = BoundEmail, DateTimeOffset? expires = null) => new(
        token,
        TenantId,
        "b2.org_admin",
        email,
        expires ?? DateTimeOffset.UtcNow.AddHours(1));

    private static (ProductionAdminInviteTokenStoreAdapter Adapter, InMemoryAdminInviteTokenStore Store, FakeListClient Client) Build(
        IReadOnlyList<PendingAdminInviteItem> items)
    {
        var store = new InMemoryAdminInviteTokenStore();
        var client = new FakeListClient(items);
        var adapter = new ProductionAdminInviteTokenStoreAdapter(
            store, client, NullLogger<ProductionAdminInviteTokenStoreAdapter>.Instance);
        return (adapter, store, client);
    }

    [Fact]
    public async Task RegistersPendingRow()
    {
        var (adapter, store, _) = Build(new[] { CliItem(email: " Admin@Acme.Example ") });
        await adapter.RefreshAsync();
        Assert.True(store.TryPeek(AdminAcceptDenial.HashToken(Token), DateTimeOffset.UtcNow, out var record));
        Assert.Equal(TenantId, record.TenantId);
        Assert.Equal("b2.org_admin", record.Role);
        Console.WriteLine($"Passed {nameof(RegistersPendingRow)}");
    }

    [Fact]
    public async Task TryViewSucceedsForCliIssuedRow()
    {
        var (adapter, store, _) = Build(new[] { CliItem() });
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.True(service.TryView(Token, out var record));
        Assert.Equal(TenantId, record.TenantId);
        Console.WriteLine($"Passed {nameof(TryViewSucceedsForCliIssuedRow)}");
    }

    [Fact]
    public async Task TryAcceptConsumesCliIssuedRow()
    {
        var (adapter, store, _) = Build(new[] { CliItem() });
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.True(service.TryAccept(Token, BoundEmail, out var record));
        Assert.Equal(TenantId, record.TenantId);
        Assert.Equal("b2.org_admin", record.Role);
        // Single-use: second accept is the generic denial.
        Assert.False(service.TryAccept(Token, BoundEmail, out _));
        Console.WriteLine($"Passed {nameof(TryAcceptConsumesCliIssuedRow)}");
    }

    [Fact]
    public async Task TryAcceptReturnsBoundEmail()
    {
        var (adapter, store, _) = Build(new[] { CliItem(email: "Bob@Acme.Example") });
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.True(service.TryAccept(Token, "bob@acme.example", out var record));
        Assert.Equal("bob@acme.example", record.Email);
        Console.WriteLine($"Passed {nameof(TryAcceptReturnsBoundEmail)}");
    }

    [Fact]
    public async Task UnknownTokenDeniedGenerically()
    {
        var (adapter, store, _) = Build(new[] { CliItem() });
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.False(service.TryView("no-such-token", out _));
        Assert.False(service.TryAccept("no-such-token", BoundEmail, out _));
        Console.WriteLine($"Passed {nameof(UnknownTokenDeniedGenerically)}");
    }

    [Fact]
    public async Task ExpiredTokenDenied()
    {
        var (adapter, store, _) = Build(new[] { CliItem(expires: DateTimeOffset.UtcNow.AddHours(-1)) });
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.False(service.TryView(Token, out _));
        Assert.False(service.TryAccept(Token, BoundEmail, out _));
        Console.WriteLine($"Passed {nameof(ExpiredTokenDenied)}");
    }

    [Fact]
    public async Task ConsumedTokenDenied()
    {
        // Consumed = absence from the GetPendingAdminInvites list
        // (rows are destroyed on accept); the RPC has no Consumed field.
        var (adapter, store, _) = Build(Array.Empty<PendingAdminInviteItem>());
        await adapter.RefreshAsync();
        var service = new AdminInviteAcceptService(store);
        Assert.False(service.TryView(Token, out _));
        Assert.False(service.TryAccept(Token, BoundEmail, out _));
        Console.WriteLine($"Passed {nameof(ConsumedTokenDenied)}");
    }

    [Fact]
    public async Task RegistrationStoresNoPlaintextToken()
    {
        var (adapter, store, _) = Build(new[] { CliItem() });
        await adapter.RefreshAsync();
        var hash = AdminAcceptDenial.HashToken(Token);
        Assert.NotEqual(Token, hash);
        Assert.True(store.TryPeek(hash, DateTimeOffset.UtcNow, out var record));
        Assert.Equal(hash, record.TokenHash);
        // The plaintext itself is not a key in the store.
        Assert.False(store.TryPeek(Token, DateTimeOffset.UtcNow, out _));
        Console.WriteLine($"Passed {nameof(RegistrationStoresNoPlaintextToken)}");
    }

    [Fact]
    public async Task EnumerationSeedsStoreFromList()
    {
        var second = CliItem(token: "cli-token-second", email: "second@acme.example");
        var (adapter, store, _) = Build(new[] { CliItem(), second });
        await adapter.RefreshAsync();
        Assert.True(store.TryPeek(AdminAcceptDenial.HashToken(Token), DateTimeOffset.UtcNow, out _));
        Assert.True(store.TryPeek(AdminAcceptDenial.HashToken("cli-token-second"), DateTimeOffset.UtcNow, out var record));
        Assert.Equal("second@acme.example", record.Email);
        Console.WriteLine($"Passed {nameof(EnumerationSeedsStoreFromList)}");
    }
}

/// <summary>Composition bar (AC10): AddTenantJourney wires the production adapter.</summary>
public sealed class AddTenantJourney
{
    [Fact]
    public void ProductionAdapterWired()
    {
        var services = new ServiceCollection();
        services.AddLogging();
        services.AddTenantJourney();
        using var provider = services.BuildServiceProvider();
        var store = provider.GetRequiredService<IAdminInviteTokenStore>();
        Assert.IsType<ProductionAdminInviteTokenStoreAdapter>(store);
        var hosted = provider.GetServices<IHostedService>();
        Assert.Contains(hosted, h => h is ProductionAdminInviteTokenStoreAdapter);
        Console.WriteLine($"Passed {nameof(ProductionAdapterWired)}");
    }
}

/// <summary>Cadence bar (AC11): startup + 5-min refresh.</summary>
public sealed class ProductionAdapter
{
    private sealed class CountingClient : IPendingAdminInviteListClient
    {
        public int Calls;
        public Task<IReadOnlyList<PendingAdminInviteItem>> ListPendingAsync(CancellationToken cancellationToken)
        {
            Calls++;
            return Task.FromResult<IReadOnlyList<PendingAdminInviteItem>>(Array.Empty<PendingAdminInviteItem>());
        }
    }

    [Fact]
    public async Task RefreshCadence()
    {
        Assert.Equal(TimeSpan.FromMinutes(5), ProductionAdminInviteTokenStoreAdapter.PollInterval);
        var client = new CountingClient();
        var adapter = new ProductionAdminInviteTokenStoreAdapter(
            new InMemoryAdminInviteTokenStore(), client,
            NullLogger<ProductionAdminInviteTokenStoreAdapter>.Instance);
        await adapter.StartAsync(CancellationToken.None);
        Assert.Equal(1, client.Calls); // startup poll
        await adapter.RefreshAsync(); // on-demand refresh entry point
        Assert.Equal(2, client.Calls);
        await adapter.StopAsync(CancellationToken.None);
        Console.WriteLine($"Passed {nameof(RefreshCadence)}");
    }
}

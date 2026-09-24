package cache

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestClosedOpSet pins the client method surface by reflection:
// exactly the TKT-163 closed op-set plus lifecycle/scope helpers.
// Any new op (SCAN/KEYS passthrough, update-in-place, Arbitrary)
// fails here — scope additions need a ticket + ADR amendment, not
// a silent method.
func TestClosedOpSet(t *testing.T) {
	methods := methodNames(reflect.TypeOf(&Client{}))
	want := []string{"Close", "Del", "Get", "Incr", "Ping", "Scoped", "Set"}
	if !equalStrings(methods, want) {
		t.Errorf("Client methods = %v, want exactly %v", methods, want)
	}

	counterMethods := methodNames(reflect.TypeOf(&RateLimitCounter{}))
	wantCounter := []string{"Close", "Incr"}
	if !equalStrings(counterMethods, wantCounter) {
		t.Errorf("RateLimitCounter methods = %v, want exactly %v", counterMethods, wantCounter)
	}
}

func methodNames(rt reflect.Type) []string {
	var out []string
	for i := 0; i < rt.NumMethod(); i++ {
		out = append(out, rt.Method(i).Name)
	}
	sort.Strings(out)
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestNoClientSideCaching is the mechanical DisableCache guard:
// counter paths must never call DoCache/DoMultiCache (stale reads
// on rate-limit state = bypass). It inspects shipped (non-test)
// source at the AST level — prose mentions in comments/doc-strings
// are allowed, CODE references fail the default suite so a future
// edit reintroducing client-side caching breaks here, not review.
func TestNoClientSideCaching(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	banned := map[string]bool{
		"DoCache": true, "DoMultiCache": true, "CacheableTTL": true,
		"NewCacheStoreFn": true, "OnInvalidations": true,
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if banned[x.Sel.Name] {
					t.Errorf("%s calls %q: client-side caching is disabled on counter paths", name, x.Sel.Name)
				}
			case *ast.Ident:
				if banned[x.Name] {
					t.Errorf("%s references %q: client-side caching is disabled on counter paths", name, x.Name)
				}
			}
			return true
		})
	}
}

// TestClientOptionContract pins the reviewed library flags without
// dialing: single-client, no client-side cache, no library retry
// (resilience owns it), checkout bound, dial budget, default user,
// TLS carried.
func TestClientOptionContract(t *testing.T) {
	cfg := Config{
		Addr: "valkey.local:6380", Slug: "acme", Password: "pw",
		PoolSize: 10, PoolTimeout: 5 * time.Second,
		DialTimeout: 3 * time.Second, OpTimeout: 2 * time.Second,
	}
	tlsCfg, err := BuildTLSConfig("", "valkey.local")
	if err != nil {
		t.Fatal(err)
	}
	opt := buildClientOption(cfg, tlsCfg)
	if !opt.ForceSingleClient {
		t.Error("ForceSingleClient must be true (single-node v1, no CLUSTER SLOTS probe)")
	}
	if !opt.DisableCache {
		t.Error("DisableCache must be true (counters never read stale)")
	}
	if !opt.DisableRetry {
		t.Error("DisableRetry must be true (retry owned by resilience.Do)")
	}
	if opt.BlockingPoolSize != 10 {
		t.Errorf("BlockingPoolSize = %d, want VALKEY_POOL_SIZE 10", opt.BlockingPoolSize)
	}
	if opt.Dialer.Timeout != 3*time.Second {
		t.Errorf("Dialer.Timeout = %s, want VALKEY_DIAL_TIMEOUT 3s", opt.Dialer.Timeout)
	}
	if opt.Username != "default" || opt.Password != "pw" {
		t.Error("AUTH must be default-user + configured password")
	}
	if len(opt.InitAddress) != 1 || opt.InitAddress[0] != "valkey.local:6380" {
		t.Errorf("InitAddress = %v, want [valkey.local:6380]", opt.InitAddress)
	}
	if opt.TLSConfig != tlsCfg {
		t.Error("TLSConfig must be the verify-full config (never nil, never insecure)")
	}
	if opt.TLSConfig.InsecureSkipVerify {
		t.Error("library TLS must never skip verification")
	}
}

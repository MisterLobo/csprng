package authz

import "testing"

// TestProviderPubkeyProvisioned pins the one-time check: a stored
// providers.pubkey counts as provisioned only at exactly 32 bytes.
// The column default '[]' (two bytes) and 31/33-byte values are not
// provisioned, so the provisioning path never skips a seeded row.
func TestProviderPubkeyProvisioned(t *testing.T) {
	cases := []struct {
		name    string
		pubkey  []byte
		want    bool
	}{
		{"EmptyDefault", []byte("[]"), false},
		{"Nil", nil, false},
		{"31Bytes", make([]byte, 31), false},
		{"33Bytes", make([]byte, 33), false},
		{"32Bytes", make([]byte, 32), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProviderPubkeyProvisioned(tc.pubkey); got != tc.want {
				t.Fatalf("ProviderPubkeyProvisioned(%d bytes) = %v, want %v", len(tc.pubkey), got, tc.want)
			}
		})
	}
}

package catalogprovision

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
)

// digestFieldLength is the byte width of the per-field length prefix:
// uint32 big-endian, unsigned, byte length of the UTF-8/ASCII field
// rendering. A zero-length prefix encodes an absent field.
const digestFieldLength = 4

func writeDigestField(w *bytes.Buffer, raw []byte) {
	var prefix [digestFieldLength]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(len(raw)))
	_, _ = w.Write(prefix[:])
	_, _ = w.Write(raw)
}

func boolDigest(v bool) []byte {
	if v {
		return []byte("true")
	}
	return []byte("false")
}

// Digest computes stripe-catalog-digest-v1 over the canonical
// projection of the artefact. The byte format is pinned:
//
//  1. Fields are hashed in FIXED order: StrVersion, Kind, ObjectID,
//     Livemode, Active, ProductRef, Interval, IntervalCount, Currency,
//     UnitAmount, MetadataPlanKey, StableHandle.
//  2. Each field renders to its raw bytes: strings verbatim as UTF-8;
//     UnitAmount and IntervalCount as decimal ASCII of the int64/int;
//     booleans as "true"/"false"; Kind as "product"/"price".
//  3. Every field is emitted as a uint32 big-endian length prefix
//     followed by exactly that many bytes (zero-length prefix = absent).
//  4. The SHA-256 of the concatenation is rendered as lowercase hex.
//
// The digest binds exactly the ruled invariants and nothing else —
// provider-added noise (RequestID, LastResponse, headers) never enters
// the projection.
func (p CanonicalProjection) Digest() string {
	var buf bytes.Buffer
	writeDigestField(&buf, []byte(p.StrVersion))
	writeDigestField(&buf, []byte(p.Kind))
	writeDigestField(&buf, []byte(p.ObjectID))
	writeDigestField(&buf, boolDigest(p.Livemode))
	writeDigestField(&buf, boolDigest(p.Active))
	writeDigestField(&buf, []byte(p.ProductRef))
	writeDigestField(&buf, []byte(p.Interval))
	writeDigestField(&buf, []byte(strconv.Itoa(p.IntervalCount)))
	writeDigestField(&buf, []byte(p.Currency))
	writeDigestField(&buf, []byte(strconv.FormatInt(p.UnitAmount, 10)))
	writeDigestField(&buf, []byte(p.MetadataPlanKey))
	writeDigestField(&buf, []byte(p.StableHandle))
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

// digestProjectionForSelection projects a read-back object into its
// canonical projection. RequestID/LastResponse-class provider noise is
// structurally absent here.
func priceProjection(p *PriceObject) CanonicalProjection {
	return CanonicalProjection{
		StrVersion:      DigestVersion,
		Kind:            KindPrice,
		ObjectID:        p.ID,
		Livemode:        p.Livemode,
		Active:          p.Active,
		ProductRef:      p.ProductRef,
		Interval:        p.Interval,
		IntervalCount:   p.IntervalCount,
		Currency:        p.Currency,
		UnitAmount:      p.UnitAmount,
		MetadataPlanKey: p.Metadata[MetadataPlanKey],
		StableHandle:    p.LookupKey,
	}
}

func productProjection(p *ProductObject) CanonicalProjection {
	return CanonicalProjection{
		StrVersion:   DigestVersion,
		Kind:         KindProduct,
		ObjectID:     p.ID,
		Livemode:     p.Livemode,
		Active:       p.Active,
		StableHandle: p.Metadata[MetadataCatalogHandle],
	}
}

package booking

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
)

type Envelope struct {
	BookingID                            string
	CiphertextEphemeral                  []byte
	CiphertextEphemeralNonce             []byte
	DHSalt                               []byte
	EphemeralConsumerPubkey              []byte
	CiphertextLT                         []byte
	CiphertextLTNonce                    []byte
	EphemeralConsumerWrappedPrivkey      []byte
	EphemeralConsumerWrappedPrivkeyNonce []byte
}

const (
	envAlg     = "AES-256-GCM"
	envVersion = 1
)

// EnvAlg / EnvVersion are the exported projection constants (TKT-051q):
// Record carries no Alg/Version, so the read projection stamps them
// from these constants, the single source for envelope alg/version.
const (
	EnvAlg     = envAlg
	EnvVersion = envVersion
)

var unsupportedEnv = &APIError{
	Status:  StatusUnprocessable,
	Code:    CodeBookingEnvelopeUnsupported,
	Message: "booking envelope unsupported",
}

// envelopeOf projects a Record's envelope columns into an Envelope.
// It returns nil when the row carries no envelope, so View.Envelope
// stays nil (omitted) for envelope-less bookings (TKT-051q). Alg/Version
// are not stored on the row; they are stamped from EnvAlg/EnvVersion.
func envelopeOf(r Record) *Envelope {
	if r.EnvelopeBookingID == "" &&
		len(r.CiphertextLT) == 0 && len(r.CiphertextLTNonce) == 0 &&
		len(r.DHSalt) == 0 && len(r.EphemeralConsumerPubkey) == 0 &&
		len(r.EphemeralConsumerWrappedPrivkey) == 0 &&
		len(r.EphemeralConsumerWrappedPrivkeyNonce) == 0 &&
		len(r.CiphertextEphemeral) == 0 && len(r.CiphertextEphemeralNonce) == 0 {
		return nil
	}
	return &Envelope{
		BookingID:                            r.EnvelopeBookingID,
		CiphertextEphemeral:                  r.CiphertextEphemeral,
		CiphertextEphemeralNonce:             r.CiphertextEphemeralNonce,
		DHSalt:                               r.DHSalt,
		EphemeralConsumerPubkey:              r.EphemeralConsumerPubkey,
		CiphertextLT:                         r.CiphertextLT,
		CiphertextLTNonce:                    r.CiphertextLTNonce,
		EphemeralConsumerWrappedPrivkey:      r.EphemeralConsumerWrappedPrivkey,
		EphemeralConsumerWrappedPrivkeyNonce: r.EphemeralConsumerWrappedPrivkeyNonce,
	}
}

func strPtr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func intPtr(v *int32) int32 {
	if v == nil {
		return 0
	}
	return *v
}

func ValidateEnvelope(req *bookingv1.BookingEnvelope) (*Envelope, *APIError) {
	if req == nil {
		return nil, nil
	}
	alg := req.GetAlg()
	version := req.GetVersion()
	bookingID := req.GetBookingId()
	ceB64 := req.GetCiphertextEphemeralB64()
	cenB64 := req.GetCiphertextEphemeralNonceB64()
	ltB64 := req.GetCiphertextLtB64()
	ltnB64 := req.GetCiphertextLtNonceB64()
	dsB64 := req.GetDhSaltB64()
	epB64 := req.GetEphemeralConsumerPubkeyB64()
	wcB64 := req.GetEphemeralConsumerWrappedPrivkeyB64()
	wcnB64 := req.GetEphemeralConsumerWrappedPrivkeyNonceB64()

	if alg == "" && version == 0 && bookingID == "" && ceB64 == "" && cenB64 == "" &&
		ltB64 == "" && ltnB64 == "" && dsB64 == "" && epB64 == "" && wcB64 == "" && wcnB64 == "" {
		return nil, nil
	}
	if alg != envAlg {
		return nil, unsupportedEnv
	}
	if version != envVersion {
		return nil, unsupportedEnv
	}

	g1Fields := []string{ceB64, cenB64, dsB64, epB64}
	g1Present := countNonEmpty(g1Fields)
	g1 := g1Present > 0
	if g1 && g1Present != len(g1Fields) {
		return nil, unsupportedEnv
	}
	g2Fields := []string{ltB64, ltnB64}
	g2Present := countNonEmpty(g2Fields)
	g2 := g2Present > 0
	if g2 && g2Present != len(g2Fields) {
		return nil, unsupportedEnv
	}
	g3Fields := []string{wcB64, wcnB64}
	g3Present := countNonEmpty(g3Fields)
	g3 := g3Present > 0
	if g3 && g3Present != len(g3Fields) {
		return nil, unsupportedEnv
	}
	if !g1 {
		return nil, unsupportedEnv
	}
	// closed set: G2/G3 only allowed with G1 (already), any subset of {G2,G3} ok
	if err := validateBookingID(bookingID); err != nil {
		return nil, unsupportedEnv
	}

	dec := func(s string) ([]byte, bool) {
		if s == "" {
			return nil, true
		}
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err == nil {
			return b, true
		}
		b, err = base64.URLEncoding.DecodeString(s)
		if err == nil {
			return b, true
		}
		return nil, false
	}

	ce, ok := dec(ceB64)
	if !ok {
		return nil, unsupportedEnv
	}
	cen, ok := dec(cenB64)
	if !ok {
		return nil, unsupportedEnv
	}
	ds, ok := dec(dsB64)
	if !ok {
		return nil, unsupportedEnv
	}
	ep, ok := dec(epB64)
	if !ok {
		return nil, unsupportedEnv
	}
	if ceB64 != "" {
		if len(cen) != 12 {
			return nil, unsupportedEnv
		}
	}
	if dsB64 != "" && len(ds) != 32 {
		return nil, unsupportedEnv
	}
	if epB64 != "" && len(ep) != 32 {
		return nil, unsupportedEnv
	}

	env := &Envelope{
		BookingID:                bookingID,
		CiphertextEphemeral:      ce,
		CiphertextEphemeralNonce: cen,
		DHSalt:                   ds,
		EphemeralConsumerPubkey:  ep,
	}
	if g2 {
		cl, ok := dec(ltB64)
		if !ok {
			return nil, unsupportedEnv
		}
		cln, ok := dec(ltnB64)
		if !ok {
			return nil, unsupportedEnv
		}
		if len(cln) != 12 {
			return nil, unsupportedEnv
		}
		env.CiphertextLT = cl
		env.CiphertextLTNonce = cln
	}
	if g3 {
		wc, ok := dec(wcB64)
		if !ok {
			return nil, unsupportedEnv
		}
		wcn, ok := dec(wcnB64)
		if !ok {
			return nil, unsupportedEnv
		}
		if len(wcn) != 12 {
			return nil, unsupportedEnv
		}
		env.EphemeralConsumerWrappedPrivkey = wc
		env.EphemeralConsumerWrappedPrivkeyNonce = wcn
	}
	return env, nil
}

func countNonEmpty(s []string) int {
	n := 0
	for _, v := range s {
		if v != "" {
			n++
		}
	}
	return n
}

func validateBookingID(s string) error {
	if s == "" {
		return unsupportedEnv
	}
	if !utf8.ValidString(s) {
		return unsupportedEnv
	}
	if len([]byte(s)) > 128 {
		return unsupportedEnv
	}
	// control chars / whitespace trim
	if strings.TrimSpace(s) != s {
		return unsupportedEnv
	}
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return unsupportedEnv
		}
	}
	return nil
}

// unused import guard
var _ = intPtr
var _ = strPtr

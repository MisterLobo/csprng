package audit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
)

type recordingSearchWriter struct {
	rec  SearchAuditRecord
	err  error
	seen bool
}

func (w *recordingSearchWriter) WriteSearchAudit(_ context.Context, rec SearchAuditRecord) error {
	w.rec = rec
	w.seen = true
	return w.err
}

// failingSearchWriter always fails, simulating an unavailable audit sink.
type failingSearchWriter struct{}

func (failingSearchWriter) WriteSearchAudit(_ context.Context, _ SearchAuditRecord) error {
	return errors.New("audit sink unavailable")
}

func testSearchRecord() SearchAuditRecord {
	return SearchAuditRecord{
		EnvelopeHash:       "env-hash",
		StageName:          "stage_7_ranking",
		CandidateCountIn:   40,
		CandidateCountOut:  10,
		RubricVersion:      "v3",
		ESTScoreComponents: []ESTScoreComponents{{ProviderID: "p1", ESTScore: 0.1, RubricScore: 0.7, FinalScore: 0.8}},
		FinalRankedIds:     []string{"p1", "p2"},
	}
}

// TestEmitStageAuditFailureNonBlocking proves the Stage 8 contract: a
// failed audit write is swallowed and does not block result delivery.
func TestEmitStageAuditFailureNonBlocking(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := testSearchRecord()

	if ok := EmitStageAudit(context.Background(), logger, failingSearchWriter{}, rec); ok {
		t.Fatal("EmitStageAudit returned true on a failed write; it must be best-effort")
	}
	// A nil writer is also non-blocking.
	if ok := EmitStageAudit(context.Background(), logger, nil, rec); ok {
		t.Fatal("EmitStageAudit returned true with no writer configured")
	}
	// A nil logger must not panic.
	if ok := EmitStageAudit(context.Background(), nil, failingSearchWriter{}, rec); ok {
		t.Fatal("EmitStageAudit returned true on a failed write (nil logger)")
	}
}

func TestEmitStageAuditPersists(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := &recordingSearchWriter{}
	rec := testSearchRecord()

	if ok := EmitStageAudit(context.Background(), logger, w, rec); !ok {
		t.Fatal("EmitStageAudit returned false on a successful write")
	}
	if !w.seen {
		t.Fatal("writer was never called")
	}
	if w.rec.EnvelopeHash != rec.EnvelopeHash || w.rec.StageName != rec.StageName {
		t.Fatalf("writer received %+v, want %+v", w.rec, rec)
	}
	if len(w.rec.ESTScoreComponents) != 1 || len(w.rec.FinalRankedIds) != 2 {
		t.Fatalf("writer received incomplete components: %+v", w.rec)
	}
}

func TestSearchAuditRecordFieldSet(t *testing.T) {
	rec := testSearchRecord()
	if rec.EnvelopeHash == "" || rec.StageName == "" || rec.RubricVersion == "" {
		t.Fatal("record fields are not populated")
	}
	_ = rec.CandidateCountIn
	_ = rec.CandidateCountOut
}

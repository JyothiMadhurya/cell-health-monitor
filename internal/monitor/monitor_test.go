package monitor

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

// fakeFixer records which fixes were applied.
type fakeFixer struct{ applied []network.Action }

func (f *fakeFixer) ApplyFix(cellID string, a network.Action) error {
	f.applied = append(f.applied, a)
	return nil
}

var cell = network.Cell{ID: "LKP-001", Name: "Mjärdevi"}

func healthy(i int) network.KPI {
	return network.KPI{
		CellID:         cell.ID,
		Time:           time.Unix(int64(i), 0),
		Users:          100 + i%5,
		ThroughputMbps: 50 + float64(i%3) - 1,
		DropRatePct:    0.5 + 0.02*float64(i%3),
		LatencyMs:      20 + float64(i%2),
	}
}

func overloaded(i int) network.KPI {
	k := healthy(i)
	k.Users = 180
	k.ThroughputMbps = 17
	return k
}

// newWithProblem returns a monitor whose only cell has an open overload insight.
func newWithProblem(t *testing.T) (*Monitor, *fakeFixer) {
	t.Helper()
	fixer := &fakeFixer{}
	m := New([]network.Cell{cell}, fixer, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for i := 0; i < 20; i++ {
		m.Process(healthy(i))
	}
	for i := 20; i < 23; i++ {
		m.Process(overloaded(i))
	}
	got := m.Insights()
	if len(got) != 1 {
		t.Fatalf("insights = %d, want 1", len(got))
	}
	if got[0].Cause != "Overload" || got[0].Status != NeedsApproval {
		t.Fatalf("insight = %q/%q, want Overload/needs-approval", got[0].Cause, got[0].Status)
	}
	return m, fixer
}

func TestApprovedFixThatWorksIsResolved(t *testing.T) {
	m, fixer := newWithProblem(t)
	id := m.Insights()[0].ID

	if _, err := m.Approve(id); err != nil {
		t.Fatal(err)
	}
	if len(fixer.applied) != 1 || fixer.applied[0] != network.ActionLoadBalance {
		t.Fatalf("applied = %v, want [load-balance]", fixer.applied)
	}
	if s := m.Cells()[0].Status; s != StatusFixing {
		t.Fatalf("cell status = %q, want fixing", s)
	}

	// The KPIs recover, so the fix is confirmed.
	for i := 30; i < 33; i++ {
		m.Process(healthy(i))
	}
	if s := m.Insights()[0].Status; s != Resolved {
		t.Fatalf("status = %q, want resolved", s)
	}
	if s := m.Cells()[0].Status; s != StatusHealthy {
		t.Fatalf("cell status = %q, want healthy", s)
	}
}

func TestApprovedFixThatDoesNotWorkIsEscalated(t *testing.T) {
	m, _ := newWithProblem(t)
	id := m.Insights()[0].ID
	if _, err := m.Approve(id); err != nil {
		t.Fatal(err)
	}
	// The KPIs stay bad: the fix did not help, so a person takes over.
	for i := 30; i < 30+verifyMaxChecks; i++ {
		m.Process(overloaded(i))
	}
	if s := m.Insights()[0].Status; s != Escalated {
		t.Fatalf("status = %q, want escalated", s)
	}
}

func TestOneOpenInsightPerCell(t *testing.T) {
	m, _ := newWithProblem(t)
	for i := 30; i < 60; i++ {
		m.Process(overloaded(i))
	}
	if n := len(m.Insights()); n != 1 {
		t.Fatalf("insights = %d, want 1 while the first is still open", n)
	}
}

func TestApproveErrors(t *testing.T) {
	m, _ := newWithProblem(t)
	id := m.Insights()[0].ID

	if _, err := m.Approve(999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
	if _, err := m.Dismiss(id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Approve(id); !errors.Is(err, ErrWrongState) {
		t.Errorf("dismissed insight: err = %v, want ErrWrongState", err)
	}
}

func TestInvalidSamplesAreSkipped(t *testing.T) {
	m := New([]network.Cell{cell}, &fakeFixer{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	bad := healthy(1)
	bad.LatencyMs = -5
	m.Process(bad)
	m.Process(network.KPI{CellID: "NOPE", Time: time.Unix(1, 0)})

	if got := m.Summary().InvalidSamples; got != 2 {
		t.Fatalf("invalid samples = %d, want 2", got)
	}
	if h, _ := m.History(cell.ID); len(h) != 0 {
		t.Fatalf("history has %d samples, want 0", len(h))
	}
}

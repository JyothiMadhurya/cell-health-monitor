package network

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOnlyTheRightFixRepairsAFault(t *testing.T) {
	s := NewSimulator(Config{Seed: 1})
	id := s.Cells()[0].ID

	if err := s.InjectFault(id, FaultRadio); err != nil {
		t.Fatal(err)
	}
	// The wrong fix changes nothing...
	if err := s.ApplyFix(id, ActionLoadBalance); err != nil {
		t.Fatal(err)
	}
	if got := s.cells[0].fault; got != FaultRadio {
		t.Fatalf("after wrong fix: fault = %q, want radio", got)
	}
	// ...the right fix repairs it.
	if err := s.ApplyFix(id, ActionRestartRadio); err != nil {
		t.Fatal(err)
	}
	if got := s.cells[0].fault; got != FaultNone {
		t.Fatalf("after right fix: fault = %q, want none", got)
	}
}

func TestFaultsChangeTheKPIs(t *testing.T) {
	s := NewSimulator(Config{Seed: 7})
	c := s.cells[0]
	now := time.Now()
	before := s.next(c, now)

	if err := s.InjectFault(c.cell.ID, FaultTransport); err != nil {
		t.Fatal(err)
	}
	after := s.next(c, now)
	if after.LatencyMs < 2*before.LatencyMs {
		t.Fatalf("latency %v -> %v, want a big jump during transport congestion", before.LatencyMs, after.LatencyMs)
	}
}

func TestUnknownInput(t *testing.T) {
	s := NewSimulator(Config{Seed: 1})
	if err := s.InjectFault("NOPE", FaultRadio); !errors.Is(err, ErrUnknownCell) {
		t.Errorf("unknown cell: err = %v, want ErrUnknownCell", err)
	}
	if _, err := ParseFault("fire"); err == nil {
		t.Error("ParseFault accepted an unknown fault")
	}
}

func TestRunSendsKPIsAndStops(t *testing.T) {
	s := NewSimulator(Config{Seed: 1, Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan KPI, 100)

	done := make(chan struct{})
	go func() {
		s.Run(ctx, out)
		close(done)
	}()

	got := <-out
	if got.CellID == "" || got.Users <= 0 {
		t.Fatalf("unexpected KPI: %+v", got)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after the context was cancelled")
	}
}

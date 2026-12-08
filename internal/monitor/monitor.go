// Package monitor ties the pipeline together. For every KPI it stores the
// value, asks the detector whether the cell looks normal, opens an insight
// when a problem starts, and checks whether an approved fix really worked.
package monitor

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/detect"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/diagnose"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

// Errors returned by Approve and Dismiss.
var (
	ErrNotFound       = errors.New("not found")
	ErrWrongState     = errors.New("insight is not waiting for approval")
	ErrNoAutomaticFix = errors.New("no automatic fix for this cause; an engineer is needed")
)

const (
	historySize     = 60 // KPIs kept per cell
	trendSize       = 30 // speeds shown in the dashboard sparkline
	verifyHealthy   = 3  // healthy samples in a row that confirm a fix
	verifyMaxChecks = 10 // samples to wait before giving up on a fix
)

// Fixer applies a fix to the network.
type Fixer interface {
	ApplyFix(cellID string, a network.Action) error
}

// Status is the health of a cell as shown to the operator.
type Status string

const (
	StatusLearning Status = "learning" // still learning what normal looks like
	StatusHealthy  Status = "healthy"
	StatusWarning  Status = "warning" // abnormal, but not long enough to alert
	StatusProblem  Status = "problem"
	StatusFixing   Status = "fixing" // a fix was approved and is being verified
)

// InsightStatus is where an insight is in its life.
type InsightStatus string

const (
	NeedsApproval InsightStatus = "needs-approval"
	Verifying     InsightStatus = "verifying"
	Resolved      InsightStatus = "resolved"
	Escalated     InsightStatus = "escalated"
	Dismissed     InsightStatus = "dismissed"
)

// Insight is a detected problem, its likely cause and the suggested fix.
type Insight struct {
	ID       int    `json:"id"`
	CellID   string `json:"cellId"`
	CellName string `json:"cellName"`
	diagnose.Diagnosis
	Status    InsightStatus `json:"status"`
	Note      string        `json:"note,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`

	healthyStreak int // verification: healthy samples in a row
	checks        int // verification: samples seen since the fix
}

// CellView is a cell as shown in the API and the dashboard.
type CellView struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Status Status           `json:"status"`
	Latest *network.KPI     `json:"latest,omitempty"`
	Normal *detect.Baseline `json:"normal,omitempty"`
	Trend  []float64        `json:"trend"` // recent speeds, oldest first
}

// Summary counts cells and insights for the dashboard tiles.
type Summary struct {
	Cells          int `json:"cells"`
	Healthy        int `json:"healthy"`
	Learning       int `json:"learning"`
	Warning        int `json:"warning"`
	Problem        int `json:"problem"`
	Fixing         int `json:"fixing"`
	NeedsApproval  int `json:"needsApproval"`
	Resolved       int `json:"resolved"`
	Escalated      int `json:"escalated"`
	InvalidSamples int `json:"invalidSamples"`
}

type cellState struct {
	cell    network.Cell
	history []network.KPI
	last    detect.Result
	seen    bool
}

// Monitor is safe to use from many goroutines.
type Monitor struct {
	det   *detect.Detector
	fixer Fixer
	log   *slog.Logger
	now   func() time.Time

	mu       sync.RWMutex
	order    []string
	cells    map[string]*cellState
	insights []*Insight
	nextID   int
	invalid  int
}

// New creates a monitor for the given cells.
func New(cells []network.Cell, fixer Fixer, log *slog.Logger) *Monitor {
	m := &Monitor{
		det:   detect.New(detect.DefaultConfig()),
		fixer: fixer,
		log:   log,
		now:   time.Now,
		cells: map[string]*cellState{},
	}
	for _, c := range cells {
		m.order = append(m.order, c.ID)
		m.cells[c.ID] = &cellState{cell: c}
	}
	return m
}

// Run processes KPIs from the channel until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context, in <-chan network.KPI) {
	for {
		select {
		case <-ctx.Done():
			return
		case k := <-in:
			m.Process(k)
		}
	}
}

// Process handles one KPI sample.
func (m *Monitor) Process(k network.KPI) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cs, ok := m.cells[k.CellID]
	if !ok || !valid(k) {
		// Broken data is counted and skipped, never guessed.
		m.invalid++
		m.log.Warn("skipped invalid sample", "cell", k.CellID)
		return
	}

	res := m.det.Observe(k)
	cs.seen = true
	cs.last = res
	cs.history = append(cs.history, k)
	if len(cs.history) > historySize {
		cs.history = cs.history[len(cs.history)-historySize:]
	}

	if in := m.activeLocked(k.CellID); in != nil && in.Status == Verifying {
		m.verifyLocked(in, res.Healthy)
	}

	if res.Alert && m.activeLocked(k.CellID) == nil {
		d := diagnose.Diagnose(k, res.Normal)
		m.nextID++
		now := m.now()
		m.insights = append(m.insights, &Insight{
			ID:        m.nextID,
			CellID:    k.CellID,
			CellName:  cs.cell.Name,
			Diagnosis: d,
			Status:    NeedsApproval,
			CreatedAt: now,
			UpdatedAt: now,
		})
		m.log.Info("problem detected", "cell", k.CellID, "cause", d.Cause, "insight", m.nextID)
	}
}

// verifyLocked decides whether an approved fix worked.
func (m *Monitor) verifyLocked(in *Insight, healthy bool) {
	in.checks++
	if healthy {
		in.healthyStreak++
	} else {
		in.healthyStreak = 0
	}
	switch {
	case in.healthyStreak >= verifyHealthy:
		in.Status = Resolved
		in.Note = "The KPIs are back to normal. The fix worked."
		in.UpdatedAt = m.now()
		m.log.Info("fix verified", "cell", in.CellID, "insight", in.ID)
	case in.checks >= verifyMaxChecks:
		in.Status = Escalated
		in.Note = "The KPIs did not recover after the fix. Handed over to an engineer."
		in.UpdatedAt = m.now()
		m.log.Warn("fix did not help", "cell", in.CellID, "insight", in.ID)
	}
}

// Approve applies the suggested fix. The insight then waits for the KPIs
// to confirm that the fix worked.
func (m *Monitor) Approve(id int) (Insight, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.findLocked(id)
	if in == nil {
		return Insight{}, ErrNotFound
	}
	if in.Status != NeedsApproval {
		return *in, ErrWrongState
	}
	if in.Action == network.ActionNone {
		return *in, ErrNoAutomaticFix
	}
	if err := m.fixer.ApplyFix(in.CellID, in.Action); err != nil {
		return *in, err
	}
	in.Status = Verifying
	in.Note = "Fix applied. Watching the KPIs to confirm it worked."
	in.UpdatedAt = m.now()
	m.log.Info("fix approved", "cell", in.CellID, "action", in.Action, "insight", in.ID)
	return *in, nil
}

// Dismiss closes an insight without applying a fix.
func (m *Monitor) Dismiss(id int) (Insight, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.findLocked(id)
	if in == nil {
		return Insight{}, ErrNotFound
	}
	if in.Status != NeedsApproval {
		return *in, ErrWrongState
	}
	in.Status = Dismissed
	in.Note = "Dismissed by the operator."
	in.UpdatedAt = m.now()
	return *in, nil
}

// Insights returns all insights, newest first.
func (m *Monitor) Insights() []Insight {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Insight, 0, len(m.insights))
	for i := len(m.insights) - 1; i >= 0; i-- {
		out = append(out, *m.insights[i])
	}
	return out
}

// Cells returns every cell with its current status. Cells that need
// attention come first.
func (m *Monitor) Cells() []CellView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]CellView, 0, len(m.order))
	for _, id := range m.order {
		cs := m.cells[id]
		v := CellView{ID: cs.cell.ID, Name: cs.cell.Name, Status: m.statusLocked(cs), Trend: []float64{}}
		if n := len(cs.history); n > 0 {
			latest := cs.history[n-1]
			v.Latest = &latest
			for _, k := range cs.history[max(0, n-trendSize):] {
				v.Trend = append(v.Trend, k.ThroughputMbps)
			}
		}
		if cs.last.Ready {
			normal := cs.last.Normal
			normal.Users = math.Round(normal.Users)
			v.Normal = &normal
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].Status) < rank(out[j].Status) })
	return out
}

// History returns the recent KPIs of one cell, oldest first.
func (m *Monitor) History(cellID string) ([]network.KPI, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cs, ok := m.cells[cellID]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]network.KPI{}, cs.history...), nil
}

// Summary counts cells by status and insights by outcome.
func (m *Monitor) Summary() Summary {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := Summary{Cells: len(m.order), InvalidSamples: m.invalid}
	for _, id := range m.order {
		switch m.statusLocked(m.cells[id]) {
		case StatusHealthy:
			s.Healthy++
		case StatusLearning:
			s.Learning++
		case StatusWarning:
			s.Warning++
		case StatusProblem:
			s.Problem++
		case StatusFixing:
			s.Fixing++
		}
	}
	for _, in := range m.insights {
		switch in.Status {
		case NeedsApproval:
			s.NeedsApproval++
		case Resolved:
			s.Resolved++
		case Escalated:
			s.Escalated++
		}
	}
	return s
}

func (m *Monitor) statusLocked(cs *cellState) Status {
	if in := m.activeLocked(cs.cell.ID); in != nil {
		if in.Status == Verifying {
			return StatusFixing
		}
		return StatusProblem
	}
	switch {
	case !cs.seen || !cs.last.Ready:
		return StatusLearning
	case cs.last.Alerting:
		return StatusProblem
	case !cs.last.Healthy:
		return StatusWarning
	default:
		return StatusHealthy
	}
}

// activeLocked returns the open or verifying insight of a cell, if any.
func (m *Monitor) activeLocked(cellID string) *Insight {
	for _, in := range m.insights {
		if in.CellID == cellID && (in.Status == NeedsApproval || in.Status == Verifying) {
			return in
		}
	}
	return nil
}

func (m *Monitor) findLocked(id int) *Insight {
	for _, in := range m.insights {
		if in.ID == id {
			return in
		}
	}
	return nil
}

func valid(k network.KPI) bool {
	for _, v := range []float64{k.ThroughputMbps, k.DropRatePct, k.LatencyMs} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
	}
	return k.Users >= 0 && !k.Time.IsZero()
}

func rank(s Status) int {
	switch s {
	case StatusProblem:
		return 0
	case StatusFixing:
		return 1
	case StatusWarning:
		return 2
	case StatusHealthy:
		return 3
	default:
		return 4
	}
}

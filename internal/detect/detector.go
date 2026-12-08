// Package detect finds cells that behave differently from their own normal.
package detect

import (
	"math"
	"sync"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

// Config tunes the detector.
type Config struct {
	Window      int     // how many normal samples form a cell's baseline
	MinSamples  int     // samples needed before a cell is judged at all
	Threshold   float64 // how many standard deviations count as unusual
	MinChange   float64 // how much worse than normal a value must be to matter (0.25 = 25%)
	Consecutive int     // abnormal samples in a row before raising an alert
}

// DefaultConfig works well for the simulator.
func DefaultConfig() Config {
	return Config{Window: 30, MinSamples: 10, Threshold: 3, MinChange: 0.25, Consecutive: 3}
}

// Baseline is what normal looks like for one cell.
type Baseline struct {
	Users          float64 `json:"users"`
	ThroughputMbps float64 `json:"throughputMbps"`
	DropRatePct    float64 `json:"dropRatePct"`
	LatencyMs      float64 `json:"latencyMs"`
}

// Deviation is one metric that is far from normal.
type Deviation struct {
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Normal float64 `json:"normal"`
	Z      float64 `json:"z"` // distance from normal, in standard deviations
}

// Result is the detector's verdict on one KPI sample.
type Result struct {
	Ready      bool        // false while the cell is still learning its normal
	Healthy    bool        // no metric is far from normal
	Deviations []Deviation // the metrics that are far from normal
	Alerting   bool        // the cell is in an ongoing problem
	Alert      bool        // a new problem starts with this sample
	Normal     Baseline    // the cell's normal, for explaining the problem
}

type cellState struct {
	normal   []network.KPI // recent samples that looked normal
	streak   int           // abnormal samples in a row
	alerting bool
}

// Detector keeps a separate baseline for every cell, because a busy city
// cell and a quiet suburban cell have very different "normal" values.
type Detector struct {
	cfg   Config
	mu    sync.Mutex
	cells map[string]*cellState
}

// New creates a detector.
func New(cfg Config) *Detector {
	return &Detector{cfg: cfg, cells: map[string]*cellState{}}
}

// Observe judges one sample against the cell's own normal.
func (d *Detector) Observe(k network.KPI) Result {
	d.mu.Lock()
	defer d.mu.Unlock()

	st := d.cells[k.CellID]
	if st == nil {
		st = &cellState{}
		d.cells[k.CellID] = st
	}

	// Learning phase: collect samples before judging anything.
	if len(st.normal) < d.cfg.MinSamples {
		st.normal = append(st.normal, k)
		return Result{Healthy: true}
	}

	mean, spread := stats(st.normal)
	var devs []Deviation

	// A value is a problem only if it is both unusual for this cell (z-score)
	// and big enough to matter (MinChange). Only the bad direction counts:
	// lower speed, more dropped calls, more delay.
	if z := zscore(k.ThroughputMbps, mean.ThroughputMbps, spread.ThroughputMbps); z <= -d.cfg.Threshold &&
		k.ThroughputMbps <= mean.ThroughputMbps*(1-d.cfg.MinChange) {
		devs = append(devs, Deviation{Metric: "throughput", Value: k.ThroughputMbps, Normal: mean.ThroughputMbps, Z: z})
	}
	if z := zscore(k.DropRatePct, mean.DropRatePct, spread.DropRatePct); z >= d.cfg.Threshold &&
		k.DropRatePct >= mean.DropRatePct*(1+d.cfg.MinChange) {
		devs = append(devs, Deviation{Metric: "dropRate", Value: k.DropRatePct, Normal: mean.DropRatePct, Z: z})
	}
	if z := zscore(k.LatencyMs, mean.LatencyMs, spread.LatencyMs); z >= d.cfg.Threshold &&
		k.LatencyMs >= mean.LatencyMs*(1+d.cfg.MinChange) {
		devs = append(devs, Deviation{Metric: "latency", Value: k.LatencyMs, Normal: mean.LatencyMs, Z: z})
	}

	res := Result{Ready: true, Normal: mean, Deviations: devs}

	if len(devs) == 0 {
		// Only normal samples join the baseline, so a long problem can
		// never slowly become the new "normal".
		st.normal = append(st.normal, k)
		if len(st.normal) > d.cfg.Window {
			st.normal = st.normal[len(st.normal)-d.cfg.Window:]
		}
		st.streak = 0
		st.alerting = false
		res.Healthy = true
		return res
	}

	// One bad sample can be noise. Only a streak raises an alert, and only
	// once per problem.
	st.streak++
	if !st.alerting && st.streak >= d.cfg.Consecutive {
		st.alerting = true
		res.Alert = true
	}
	res.Alerting = st.alerting
	return res
}

// stats returns the mean and the spread (standard deviation) of each metric.
func stats(samples []network.KPI) (mean, spread Baseline) {
	n := float64(len(samples))
	for _, k := range samples {
		mean.Users += float64(k.Users) / n
		mean.ThroughputMbps += k.ThroughputMbps / n
		mean.DropRatePct += k.DropRatePct / n
		mean.LatencyMs += k.LatencyMs / n
	}
	for _, k := range samples {
		spread.ThroughputMbps += sq(k.ThroughputMbps-mean.ThroughputMbps) / n
		spread.DropRatePct += sq(k.DropRatePct-mean.DropRatePct) / n
		spread.LatencyMs += sq(k.LatencyMs-mean.LatencyMs) / n
	}
	spread.ThroughputMbps = floor(math.Sqrt(spread.ThroughputMbps), mean.ThroughputMbps)
	spread.DropRatePct = floor(math.Sqrt(spread.DropRatePct), mean.DropRatePct)
	spread.LatencyMs = floor(math.Sqrt(spread.LatencyMs), mean.LatencyMs)
	return mean, spread
}

// floor stops a very steady metric from making tiny changes look huge.
func floor(spread, mean float64) float64 {
	return math.Max(spread, math.Max(0.02*math.Abs(mean), 0.01))
}

func zscore(v, mean, spread float64) float64 { return (v - mean) / spread }

func sq(v float64) float64 { return v * v }

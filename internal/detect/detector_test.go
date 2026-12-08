package detect

import (
	"testing"
	"time"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

// normal returns a healthy sample with a little natural variation.
func normal(i int) network.KPI {
	return network.KPI{
		CellID:         "LKP-001",
		Time:           time.Unix(int64(i), 0),
		Users:          100 + i%5,
		ThroughputMbps: 50 + float64(i%3) - 1,
		DropRatePct:    0.5 + 0.02*float64(i%3),
		LatencyMs:      20 + float64(i%2),
	}
}

// slow returns a sample with a clearly too low speed.
func slow(i int) network.KPI {
	k := normal(i)
	k.ThroughputMbps = 15
	return k
}

// warmUp feeds enough normal samples for the detector to be ready.
func warmUp(d *Detector) {
	for i := 0; i < 20; i++ {
		d.Observe(normal(i))
	}
}

func TestDetector(t *testing.T) {
	tests := []struct {
		name       string
		samples    []network.KPI
		wantAlerts int
		lastHealth bool
	}{
		{
			name:       "normal values never alert",
			samples:    []network.KPI{normal(21), normal(22), normal(23), normal(24)},
			wantAlerts: 0,
			lastHealth: true,
		},
		{
			name:       "one bad sample is only a warning",
			samples:    []network.KPI{slow(21), normal(22)},
			wantAlerts: 0,
			lastHealth: true,
		},
		{
			name:       "three bad samples in a row raise an alert",
			samples:    []network.KPI{slow(21), slow(22), slow(23)},
			wantAlerts: 1,
			lastHealth: false,
		},
		{
			name:       "a long problem alerts only once",
			samples:    []network.KPI{slow(21), slow(22), slow(23), slow(24), slow(25), slow(26)},
			wantAlerts: 1,
			lastHealth: false,
		},
		{
			name:       "a new problem after recovery alerts again",
			samples:    []network.KPI{slow(21), slow(22), slow(23), normal(24), slow(25), slow(26), slow(27)},
			wantAlerts: 2,
			lastHealth: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := New(DefaultConfig())
			warmUp(d)
			alerts := 0
			var last Result
			for _, k := range tc.samples {
				last = d.Observe(k)
				if last.Alert {
					alerts++
				}
			}
			if alerts != tc.wantAlerts {
				t.Errorf("alerts = %d, want %d", alerts, tc.wantAlerts)
			}
			if last.Healthy != tc.lastHealth {
				t.Errorf("healthy = %v, want %v", last.Healthy, tc.lastHealth)
			}
		})
	}
}

func TestLearningPhaseNeverJudges(t *testing.T) {
	d := New(DefaultConfig())
	for i := 0; i < DefaultConfig().MinSamples; i++ {
		res := d.Observe(slow(i))
		if res.Ready || res.Alert || !res.Healthy {
			t.Fatalf("sample %d: got %+v, want a quiet learning result", i, res)
		}
	}
}

func TestProblemsDoNotBecomeTheNewNormal(t *testing.T) {
	d := New(DefaultConfig())
	warmUp(d)
	// A problem that lasts far longer than the baseline window...
	for i := 0; i < 100; i++ {
		d.Observe(slow(100 + i))
	}
	// ...must still be seen as a problem at the end.
	if res := d.Observe(slow(500)); res.Healthy {
		t.Fatal("a long problem was absorbed into the baseline")
	}
}

func TestOnlyTheBadDirectionCounts(t *testing.T) {
	d := New(DefaultConfig())
	warmUp(d)
	fast := normal(30)
	fast.ThroughputMbps = 120 // much faster than normal is good news, not a problem
	if res := d.Observe(fast); !res.Healthy {
		t.Fatalf("faster than normal was flagged: %+v", res.Deviations)
	}
}

func TestSmallDipsAreIgnored(t *testing.T) {
	d := New(DefaultConfig())
	warmUp(d)
	// 15% slower is statistically unusual for this steady cell, but too
	// small to matter, so it must not count as a problem.
	for i := 0; i < 5; i++ {
		dip := normal(30 + i)
		dip.ThroughputMbps = 42.5
		if res := d.Observe(dip); !res.Healthy {
			t.Fatalf("a 15%% dip was flagged: %+v", res.Deviations)
		}
	}
}

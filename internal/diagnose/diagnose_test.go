package diagnose

import (
	"testing"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/detect"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

func TestDiagnose(t *testing.T) {
	normal := detect.Baseline{Users: 100, ThroughputMbps: 50, DropRatePct: 0.5, LatencyMs: 20}

	tests := []struct {
		name       string
		kpi        network.KPI
		wantCause  string
		wantAction network.Action
	}{
		{
			name:       "many more users and low speed is an overload",
			kpi:        network.KPI{Users: 180, ThroughputMbps: 18, DropRatePct: 0.6, LatencyMs: 26},
			wantCause:  "Overload",
			wantAction: network.ActionLoadBalance,
		},
		{
			name:       "many dropped calls with normal users is a radio problem",
			kpi:        network.KPI{Users: 102, ThroughputMbps: 43, DropRatePct: 3.1, LatencyMs: 21},
			wantCause:  "Radio problem",
			wantAction: network.ActionRestartRadio,
		},
		{
			name:       "high delay with a healthy radio side is transport congestion",
			kpi:        network.KPI{Users: 98, ThroughputMbps: 35, DropRatePct: 0.5, LatencyMs: 82},
			wantCause:  "Transport congestion",
			wantAction: network.ActionRerouteTransport,
		},
		{
			name:       "nothing matches, so a person must look",
			kpi:        network.KPI{Users: 100, ThroughputMbps: 30, DropRatePct: 0.6, LatencyMs: 24},
			wantCause:  "Unclear cause",
			wantAction: network.ActionNone,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Diagnose(tc.kpi, normal)
			if got.Cause != tc.wantCause {
				t.Errorf("cause = %q, want %q", got.Cause, tc.wantCause)
			}
			if got.Action != tc.wantAction {
				t.Errorf("action = %q, want %q", got.Action, tc.wantAction)
			}
			if len(got.Evidence) == 0 {
				t.Error("a diagnosis must always show its evidence")
			}
		})
	}
}

func TestChange(t *testing.T) {
	tests := map[float64]string{1.8: "+80%", 0.35: "-65%", 6: "6.0x", 1: "+0%"}
	for in, want := range tests {
		if got := change(in); got != want {
			t.Errorf("change(%v) = %q, want %q", in, got, want)
		}
	}
}

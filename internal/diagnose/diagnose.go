// Package diagnose suggests the most likely cause of a cell problem and a fix.
package diagnose

import (
	"fmt"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/detect"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

// Diagnosis explains a problem and suggests what to do about it.
type Diagnosis struct {
	Cause      string         `json:"cause"`
	Summary    string         `json:"summary"`
	Evidence   []string       `json:"evidence"`
	Action     network.Action `json:"action"`
	ActionText string         `json:"actionText"`
	Confidence string         `json:"confidence"` // high, medium or low
}

// Diagnose compares the latest sample with the cell's normal and applies
// simple, explainable rules. Every conclusion comes with its evidence, so an
// engineer can check it before approving the fix.
func Diagnose(k network.KPI, normal detect.Baseline) Diagnosis {
	users := ratio(float64(k.Users), normal.Users)
	speed := ratio(k.ThroughputMbps, normal.ThroughputMbps)
	drops := ratio(k.DropRatePct, normal.DropRatePct)
	delay := ratio(k.LatencyMs, normal.LatencyMs)

	evidence := []string{
		fmt.Sprintf("Users: %d (normal %.0f, %s)", k.Users, normal.Users, change(users)),
		fmt.Sprintf("Speed: %.1f Mbps (normal %.1f, %s)", k.ThroughputMbps, normal.ThroughputMbps, change(speed)),
		fmt.Sprintf("Dropped calls: %.2f%% (normal %.2f%%, %s)", k.DropRatePct, normal.DropRatePct, change(drops)),
		fmt.Sprintf("Latency: %.0f ms (normal %.0f ms, %s)", k.LatencyMs, normal.LatencyMs, change(delay)),
	}

	switch {
	case users >= 1.4 && speed <= 0.7:
		return Diagnosis{
			Cause:      "Overload",
			Summary:    "Far more users than usual are sharing the cell, so everyone gets a slower connection.",
			Evidence:   evidence,
			Action:     network.ActionLoadBalance,
			ActionText: "Move part of the traffic to a neighbour cell",
			Confidence: "high",
		}
	case drops >= 3:
		confidence := "high"
		if users >= 1.2 {
			confidence = "medium" // more users could also explain some drops
		}
		return Diagnosis{
			Cause:      "Radio problem",
			Summary:    "Calls are dropping far more than usual without extra users, which points to the radio unit.",
			Evidence:   evidence,
			Action:     network.ActionRestartRadio,
			ActionText: "Restart the radio unit",
			Confidence: confidence,
		}
	case delay >= 2.5:
		return Diagnosis{
			Cause:      "Transport congestion",
			Summary:    "Delay is far above normal while the radio side looks fine, so the link behind the cell is likely congested.",
			Evidence:   evidence,
			Action:     network.ActionRerouteTransport,
			ActionText: "Send traffic over the backup transport link",
			Confidence: "high",
		}
	default:
		return Diagnosis{
			Cause:      "Unclear cause",
			Summary:    "The cell is outside its normal range, but no simple rule explains it.",
			Evidence:   evidence,
			Action:     network.ActionNone,
			ActionText: "Ask an engineer to investigate",
			Confidence: "low",
		}
	}
}

func ratio(value, normal float64) float64 {
	if normal <= 0 {
		return 1
	}
	return value / normal
}

// change writes a ratio the way people say it: "+80%", "-65%" or "6.0x".
func change(r float64) string {
	if r >= 2 {
		return fmt.Sprintf("%.1fx", r)
	}
	return fmt.Sprintf("%+.0f%%", (r-1)*100)
}

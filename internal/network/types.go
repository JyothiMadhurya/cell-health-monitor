// Package network simulates a small mobile network: cells that report
// measurements (KPIs), and that can have faults injected and fixed.
package network

import (
	"fmt"
	"time"
)

// Cell is one radio cell: the area served by one antenna.
type Cell struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// KPI is one measurement reported by a cell.
type KPI struct {
	CellID         string    `json:"cellId"`
	Time           time.Time `json:"time"`
	Users          int       `json:"users"`          // connected users
	ThroughputMbps float64   `json:"throughputMbps"` // average download speed per user
	DropRatePct    float64   `json:"dropRatePct"`    // share of calls that dropped, in percent
	LatencyMs      float64   `json:"latencyMs"`      // round-trip delay
}

// Fault is a problem that can affect a cell.
type Fault string

const (
	FaultNone      Fault = ""
	FaultOverload  Fault = "overload"  // far more users than the cell can serve
	FaultRadio     Fault = "radio"     // the radio unit misbehaves, so calls drop
	FaultTransport Fault = "transport" // the link behind the cell is congested
)

// ParseFault turns user input into a Fault.
func ParseFault(s string) (Fault, error) {
	switch f := Fault(s); f {
	case FaultOverload, FaultRadio, FaultTransport:
		return f, nil
	}
	return FaultNone, fmt.Errorf("unknown fault %q (use overload, radio or transport)", s)
}

// Action is a fix that can be applied to a cell.
type Action string

const (
	ActionNone             Action = ""
	ActionLoadBalance      Action = "load-balance"      // move users to a neighbour cell
	ActionRestartRadio     Action = "restart-radio"     // restart the radio unit
	ActionRerouteTransport Action = "reroute-transport" // use a backup transport link
)

// repairs says which fault each action repairs.
var repairs = map[Action]Fault{
	ActionLoadBalance:      FaultOverload,
	ActionRestartRadio:     FaultRadio,
	ActionRerouteTransport: FaultTransport,
}

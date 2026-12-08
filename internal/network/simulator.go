package network

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

// ErrUnknownCell is returned when a cell ID does not exist.
var ErrUnknownCell = errors.New("unknown cell")

// Config controls the simulator.
type Config struct {
	Interval   time.Duration // time between two measurements of a cell
	Seed       uint64        // random seed, so a run can be repeated
	AutoFaults bool          // inject random faults to keep the demo alive
	FaultEvery time.Duration // how often to try injecting a random fault
}

// cellSim holds the simulated state of one cell.
type cellSim struct {
	cell      Cell
	baseUsers float64
	baseSpeed float64
	baseDrop  float64
	baseLat   float64
	fault     Fault
	faultLeft int // samples until the fault clears by itself (an engineer on site)
	tick      int
}

// Simulator pretends to be a small mobile network in Linköping.
type Simulator struct {
	cfg   Config
	mu    sync.Mutex // protects rng and every cellSim
	rng   *rand.Rand
	cells []*cellSim
}

// NewSimulator creates twelve cells with slightly different normal behaviour.
func NewSimulator(cfg Config) *Simulator {
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	if cfg.FaultEvery <= 0 {
		cfg.FaultEvery = 20 * time.Second
	}
	s := &Simulator{
		cfg: cfg,
		rng: rand.New(rand.NewPCG(cfg.Seed, cfg.Seed^0x9e3779b97f4a7c15)),
	}
	names := []string{
		"Mjärdevi", "Resecentrum", "Stora torget", "Campus Valla",
		"Ryd", "Lambohov", "Tornby", "Skäggetorp",
		"Vasastaden", "Tannefors", "Gottfridsberg", "Hjulsbro",
	}
	for i, name := range names {
		s.cells = append(s.cells, &cellSim{
			cell:      Cell{ID: fmt.Sprintf("LKP-%03d", i+1), Name: name},
			baseUsers: 80 + s.rng.Float64()*120,
			baseSpeed: 35 + s.rng.Float64()*30,
			baseDrop:  0.3 + s.rng.Float64()*0.4,
			baseLat:   18 + s.rng.Float64()*10,
		})
	}
	return s
}

// Cells lists the simulated cells.
func (s *Simulator) Cells() []Cell {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Cell, 0, len(s.cells))
	for _, c := range s.cells {
		out = append(out, c.cell)
	}
	return out
}

// Run starts one goroutine per cell. Each one sends a KPI to out every
// interval until ctx is cancelled. Run returns when all goroutines stop.
func (s *Simulator) Run(ctx context.Context, out chan<- KPI) {
	var wg sync.WaitGroup
	for _, c := range s.cells {
		wg.Add(1)
		go func(c *cellSim) {
			defer wg.Done()
			ticker := time.NewTicker(s.cfg.Interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-ticker.C:
					k := s.next(c, now)
					select {
					case out <- k:
					case <-ctx.Done():
						return
					}
				}
			}
		}(c)
	}
	if s.cfg.AutoFaults {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.autoFaults(ctx)
		}()
	}
	wg.Wait()
}

// InjectFault puts a fault on a cell. It clears by itself after a while,
// unless the right fix is applied first.
func (s *Simulator) InjectFault(cellID string, f Fault) error {
	if _, err := ParseFault(string(f)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.find(cellID)
	if c == nil {
		return fmt.Errorf("%w: %s", ErrUnknownCell, cellID)
	}
	s.setFault(c, f)
	return nil
}

// ApplyFix applies an action to a cell. As in a real network, a fix only
// helps if it matches the real problem, so the monitor must check the KPIs
// afterwards to know whether it worked.
func (s *Simulator) ApplyFix(cellID string, a Action) error {
	fault, ok := repairs[a]
	if !ok {
		return fmt.Errorf("unknown action %q", a)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.find(cellID)
	if c == nil {
		return fmt.Errorf("%w: %s", ErrUnknownCell, cellID)
	}
	if c.fault == fault {
		c.fault = FaultNone
		c.faultLeft = 0
	}
	return nil
}

// next produces the cell's next measurement.
func (s *Simulator) next(c *cellSim, now time.Time) KPI {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.tick++

	// A slow wave makes traffic rise and fall, like the rhythm of a day.
	wave := 1 + 0.15*math.Sin(2*math.Pi*float64(c.tick)/120)
	users := c.baseUsers * wave * s.noise(0.05)
	speed := c.baseSpeed / math.Sqrt(wave) * s.noise(0.04)
	drop := c.baseDrop * s.noise(0.15)
	lat := c.baseLat * s.noise(0.06)

	switch c.fault {
	case FaultOverload:
		users *= 1.8
		speed *= 0.35
		lat *= 1.3
	case FaultRadio:
		drop *= 6
		speed *= 0.85
	case FaultTransport:
		lat *= 4
		speed *= 0.7
	}
	if c.fault != FaultNone {
		c.faultLeft--
		if c.faultLeft <= 0 {
			c.fault = FaultNone
		}
	}

	return KPI{
		CellID:         c.cell.ID,
		Time:           now.UTC(),
		Users:          int(math.Round(users)),
		ThroughputMbps: round(speed, 1),
		DropRatePct:    round(drop, 2),
		LatencyMs:      round(lat, 1),
	}
}

// autoFaults now and then breaks a healthy cell, so there is always
// something to see in the demo. At most two cells are broken at once.
func (s *Simulator) autoFaults(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.FaultEvery)
	defer ticker.Stop()
	faults := []Fault{FaultOverload, FaultRadio, FaultTransport}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			var healthy []*cellSim
			for _, c := range s.cells {
				if c.fault == FaultNone {
					healthy = append(healthy, c)
				}
			}
			if len(s.cells)-len(healthy) < 2 && len(healthy) > 0 {
				c := healthy[s.rng.IntN(len(healthy))]
				s.setFault(c, faults[s.rng.IntN(len(faults))])
			}
			s.mu.Unlock()
		}
	}
}

// setFault must be called with s.mu held.
func (s *Simulator) setFault(c *cellSim, f Fault) {
	c.fault = f
	c.faultLeft = 90 + s.rng.IntN(60)
}

// find must be called with s.mu held.
func (s *Simulator) find(cellID string) *cellSim {
	for _, c := range s.cells {
		if c.cell.ID == cellID {
			return c
		}
	}
	return nil
}

// noise returns a random factor around 1. Must be called with s.mu held.
func (s *Simulator) noise(spread float64) float64 {
	return math.Max(0.05, 1+s.rng.NormFloat64()*spread)
}

func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

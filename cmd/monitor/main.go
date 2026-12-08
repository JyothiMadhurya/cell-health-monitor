// Command monitor runs the Cell Health Monitor: a simulated mobile network,
// the detection pipeline, the REST API and the web dashboard.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/api"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/monitor"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

func main() {
	addr := flag.String("addr", ":8080", "address to listen on")
	interval := flag.Duration("interval", time.Second, "time between two measurements of a cell")
	seed := flag.Uint64("seed", uint64(time.Now().UnixNano()), "random seed for the simulator")
	autoFaults := flag.Bool("auto-faults", true, "inject random faults now and then")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	// Stop cleanly on Ctrl+C or when a container is stopped.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sim := network.NewSimulator(network.Config{Interval: *interval, Seed: *seed, AutoFaults: *autoFaults})
	mon := monitor.New(sim.Cells(), sim, logger)

	// The pipeline: twelve cell goroutines -> one channel -> the monitor.
	kpis := make(chan network.KPI, 64)
	go sim.Run(ctx, kpis)
	go mon.Run(ctx, kpis)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.New(mon, sim, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown failed", "err", err)
		}
	}()

	logger.Info("cell health monitor started", "addr", *addr, "cells", len(sim.Cells()))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
	logger.Info("stopped")
}

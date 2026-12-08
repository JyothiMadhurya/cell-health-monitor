// Package api serves the REST API and the web dashboard.
package api

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/monitor"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

//go:embed web
var webFiles embed.FS

// Injector puts faults on cells, for demos.
type Injector interface {
	InjectFault(cellID string, f network.Fault) error
}

type server struct {
	mon *monitor.Monitor
	inj Injector
	log *slog.Logger
}

// New returns the HTTP handler for the API and the dashboard.
func New(mon *monitor.Monitor, inj Injector, log *slog.Logger) http.Handler {
	s := &server{mon: mon, inj: inj, log: log}
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err) // only fails if the embedded folder is missing at build time
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/summary", s.summary)
	mux.HandleFunc("GET /api/cells", s.cells)
	mux.HandleFunc("GET /api/cells/{id}/kpis", s.kpis)
	mux.HandleFunc("POST /api/cells/{id}/fault", s.injectFault)
	mux.HandleFunc("GET /api/insights", s.insights)
	mux.HandleFunc("POST /api/insights/{id}/approve", s.approve)
	mux.HandleFunc("POST /api/insights/{id}/dismiss", s.dismiss)
	mux.Handle("GET /", http.FileServerFS(web))
	return s.logRequests(mux)
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) summary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mon.Summary())
}

func (s *server) cells(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mon.Cells())
}

func (s *server) kpis(w http.ResponseWriter, r *http.Request) {
	history, err := s.mon.History(r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, history)
}

func (s *server) injectFault(w http.ResponseWriter, r *http.Request) {
	fault, err := network.ParseFault(r.URL.Query().Get("type"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.inj.InjectFault(r.PathValue("id"), fault); err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"cellId": r.PathValue("id"), "fault": string(fault)})
}

func (s *server) insights(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mon.Insights())
}

func (s *server) approve(w http.ResponseWriter, r *http.Request) {
	s.changeInsight(w, r, s.mon.Approve)
}

func (s *server) dismiss(w http.ResponseWriter, r *http.Request) {
	s.changeInsight(w, r, s.mon.Dismiss)
}

// changeInsight runs Approve or Dismiss for the insight in the URL.
func (s *server) changeInsight(w http.ResponseWriter, r *http.Request, change func(int) (monitor.Insight, error)) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "insight id must be a number")
		return
	}
	in, err := change(id)
	if err != nil {
		writeError(w, statusFor(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// statusFor maps errors to HTTP status codes.
func statusFor(err error) int {
	switch {
	case errors.Is(err, monitor.ErrNotFound), errors.Is(err, network.ErrUnknownCell):
		return http.StatusNotFound
	case errors.Is(err, monitor.ErrWrongState), errors.Is(err, monitor.ErrNoAutomaticFix):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// logRequests logs changes and errors. The dashboard polls every two
// seconds, so successful reads are not logged.
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.Method != http.MethodGet || rec.status >= 400 {
			s.log.Info("request", "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "took", time.Since(start).Round(time.Microsecond))
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

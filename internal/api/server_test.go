package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JyothiMadhurya/cell-health-monitor/internal/monitor"
	"github.com/JyothiMadhurya/cell-health-monitor/internal/network"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	sim := network.NewSimulator(network.Config{Seed: 1})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(New(monitor.New(sim.Cells(), sim, log), sim, log))
	t.Cleanup(srv.Close)
	return srv
}

func TestAPI(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		method, path string
		wantStatus   int
		wantBody     string
	}{
		{"GET", "/healthz", http.StatusOK, `"status":"ok"`},
		{"GET", "/api/cells", http.StatusOK, `"id":"LKP-001"`},
		{"GET", "/api/summary", http.StatusOK, `"cells":12`},
		{"GET", "/api/insights", http.StatusOK, `[]`},
		{"GET", "/api/cells/LKP-001/kpis", http.StatusOK, `[]`},
		{"GET", "/api/cells/NOPE/kpis", http.StatusNotFound, `"error"`},
		{"POST", "/api/cells/LKP-001/fault?type=radio", http.StatusAccepted, `"fault":"radio"`},
		{"POST", "/api/cells/LKP-001/fault?type=fire", http.StatusBadRequest, `unknown fault`},
		{"POST", "/api/cells/NOPE/fault?type=radio", http.StatusNotFound, `unknown cell`},
		{"POST", "/api/insights/42/approve", http.StatusNotFound, `"error"`},
		{"POST", "/api/insights/abc/approve", http.StatusBadRequest, `number`},
		{"GET", "/", http.StatusOK, `Cell Health Monitor`},
	}

	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, srv.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, _ := io.ReadAll(res.Body)

			if res.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d (body: %s)", res.StatusCode, tc.wantStatus, body)
			}
			if !strings.Contains(string(body), tc.wantBody) {
				t.Errorf("body %s does not contain %s", body, tc.wantBody)
			}
		})
	}
}

func TestCellsAreValidJSON(t *testing.T) {
	srv := newTestServer(t)
	res, err := http.Get(srv.URL + "/api/cells")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var cells []monitor.CellView
	if err := json.NewDecoder(res.Body).Decode(&cells); err != nil {
		t.Fatal(err)
	}
	if len(cells) != 12 {
		t.Fatalf("cells = %d, want 12", len(cells))
	}
	for _, c := range cells {
		if c.Status != monitor.StatusLearning {
			t.Errorf("%s: status = %q before any data, want learning", c.ID, c.Status)
		}
	}
}

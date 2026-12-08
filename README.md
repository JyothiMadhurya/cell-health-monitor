# 📡 Cell Health Monitor

[![CI](https://github.com/JyothiMadhurya/cell-health-monitor/actions/workflows/ci.yml/badge.svg)](https://github.com/JyothiMadhurya/cell-health-monitor/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)
![Dependencies](https://img.shields.io/badge/dependencies-standard_library_only-2EA043)
![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-blue)

A small Go service that watches a simulated mobile network, finds cells that are performing badly, explains the likely cause, and suggests a fix that a person approves. After the fix it checks the data again to confirm that the problem is really gone.

It is a small, self-contained version of the kind of app used in network automation (often called rApps): network data in, a trusted insight out, and a safe path from insight to action.

![Dashboard](docs/dashboard.png)

## ✨ At a glance

| | |
| --- | --- |
| 🔎 **Detect** | Each cell is compared with its own normal. A problem must be unusual *and* at least 25% worse, three samples in a row. |
| 🧠 **Explain** | Overload, radio problem or transport congestion, always shown with the evidence behind it. |
| ✅ **Act safely** | A fix runs only after a person approves it. |
| 🔁 **Verify** | The monitor checks that the KPIs recovered, or hands the problem to an engineer. |
| ⚙️ **Built with** | Go goroutines and channels, `net/http`, `log/slog`, an embedded dashboard, table-driven tests, Docker and GitHub Actions. |

## 🗺️ What it does

```mermaid
flowchart LR
    A[12 simulated cells<br/>one goroutine each] -->|KPIs on a channel| B[Monitor]
    B --> C{Detector:<br/>far from this cell's normal?}
    C -->|3 bad samples in a row| D[Cause finder:<br/>overload, radio or transport?]
    D --> E[Insight with evidence<br/>and a suggested fix]
    E -->|a person approves| F[Apply the fix]
    F --> G{Did the KPIs recover?}
    G -->|yes| H[Resolved]
    G -->|no, after 10 samples| I[Escalated to an engineer]
```

1. **Collect.** Twelve cells around Linköping each run in their own goroutine and report users, speed, dropped calls and latency every second.
2. **Detect.** Each cell is compared with its *own* normal, because a busy city cell and a quiet suburban cell look very different.
3. **Explain.** Simple, readable rules suggest the most likely cause, always with the evidence behind it.
4. **Act safely.** Nothing changes in the network until a person clicks **Approve fix**.
5. **Verify.** After the fix, the monitor watches the KPIs. If they recover, the insight is resolved. If not, it is handed to an engineer.

## 🚀 Run it

You need [Go 1.22 or newer](https://go.dev/dl/).

```sh
go run ./cmd/monitor
```

Then open http://localhost:8080. Faults are injected now and then on their own, or you can break a cell yourself with **Try it** at the top of the dashboard.

With Docker:

```sh
docker build -t cell-health-monitor .
docker run --rm -p 8080:8080 cell-health-monitor
```

Useful flags: `-addr :8080`, `-interval 1s`, `-seed 42` (repeat the same run), `-auto-faults=false`.

## 🔌 API

| Method | Path | What it does |
| --- | --- | --- |
| GET | `/healthz` | Health check |
| GET | `/api/summary` | Counts of healthy cells, problems, fixes and outcomes |
| GET | `/api/cells` | Every cell with its status, latest KPIs, normal values and speed trend |
| GET | `/api/cells/{id}/kpis` | The last 60 KPI samples of one cell |
| POST | `/api/cells/{id}/fault?type=overload\|radio\|transport` | Break a cell (for demos) |
| GET | `/api/insights` | Detected problems, newest first |
| POST | `/api/insights/{id}/approve` | Apply the suggested fix, then verify it |
| POST | `/api/insights/{id}/dismiss` | Close an insight without a fix |

Example:

```sh
curl -X POST "localhost:8080/api/cells/LKP-003/fault?type=overload"
curl localhost:8080/api/insights
curl -X POST localhost:8080/api/insights/1/approve
```

## 🧩 Design decisions

- **Every cell has its own normal.** The detector keeps the last 30 normal samples per cell and measures how far a new value is from them (a z-score).
- **A problem must be unusual *and* big enough to matter.** A value counts only if it is at least 3 standard deviations away *and* at least 25% worse than normal. Without the second rule, small dips during busy hours caused false alarms.
- **One bad sample is noise.** A problem needs three bad samples in a row before an insight is created, and it alerts only once per problem.
- **Problems never become the new normal.** Only healthy samples join the baseline, so a long outage is still seen as an outage.
- **Only the bad direction counts.** A cell that suddenly gets faster is good news, not an alert.
- **Explainable before clever.** The cause finder uses simple rules that show their evidence. An engineer can check every conclusion before approving it.
- **Human approval first, then verification.** A fix only runs after approval, and its effect is measured instead of assumed. In the simulator, as in a real network, the wrong fix simply does not help.
- **Bad data is skipped, never guessed.** Invalid samples are counted and ignored.
- **Standard library only.** No external dependencies: `net/http` routing, `log/slog` logging, `embed` for the dashboard, and graceful shutdown with `context`.

## 📁 Project structure

```
cmd/monitor/          main: wires everything together and starts the server
internal/network/     the simulated network: cells, KPIs, faults and fixes
internal/detect/      compares each cell with its own normal
internal/diagnose/    suggests the likely cause and a fix, with evidence
internal/monitor/     the pipeline: store, detect, create insights, verify fixes
internal/api/         REST API and the embedded web dashboard
```

## 🧪 Tests

```sh
go test -race -cover ./...
```

Table-driven tests cover the detector (noise, streaks, long problems, small dips), the cause finder, the full approve-and-verify loop (a fix that works and one that does not), the simulator and every API endpoint. GitHub Actions checks formatting, runs `go vet`, the tests with the race detector, the build and the Docker image on every push.

## 🔭 What I would add next

- Read real data from a message queue or a platform API instead of the simulator.
- A baseline that knows the time of day and the weekday, so a quiet night is not compared with a busy Friday evening.
- Export metrics for Prometheus and package the service as a Helm chart for Kubernetes.
- Store history in a time-series database, so it survives restarts.
- Machine-learning detection for complex patterns, and plain-language explanations from a language model that must quote its evidence.

## 🤖 How I built this

I built this project to learn Go hands-on, with the help of an AI coding assistant. I went through every part, ran it, and used the tests to check the logic.

## 📄 License

MIT

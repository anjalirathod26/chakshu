# Repository Guidelines

## Project Structure & Module Organization

Chakshu is a local-first Go daemon, CLI, and web observability tool for AI agent activity.
- `cmd/chakshu/main.go` wires all CLI commands (`daemon`, `stop`, `reset`, `count`, `logs`, `tail`, `stats`, `audit`, `import`, `export`, `ui`).
- `internal/adapter/`: agent transcript parsers (`Codex`, `ClaudeCode`, `Gemini`). Keep agent-specific parsing in its adapter and register new adapters through `internal/adapter/adapter.go`. Attributed real tokens (`input_tokens`, `output_tokens`), model names, and user prompt / assistant chat turns are handled here.
- `internal/watcher/`: tails transcript logs incrementally with checkpointed offsets.
- `internal/event/`: core `ToolCall` record definition including model attribution.
- `internal/store/`: persists tool calls, outcomes, durations, real input/output tokens, models, and file offsets in SQLite with automatic schema migration and backfill.
- `internal/formatter/`: row formatting, wrapper unwrapping, home-path collapsing, short session ID collision resolution, column alignment, and terminal truncation.
- `internal/audit/`: security and safety anomaly detection (destructive commands, credential leaks, remote script execution, path traversal).
- `internal/stats/`: session and agent telemetry aggregation, model-wise session metrics (`ModelStat`), latency distributions, failure rates, model-specific pricing calculation, session title extraction from user prompts, and 5-minute active window tracking. Chat turns (`kind: "message"`) are excluded from failure rates.
- `internal/importer/`: retroactive transcript log file and directory ingestion with SQLite batch commits.
- `internal/exporter/`: structured JSON and CSV telemetry export.
- `internal/ui/`: embedded HTTP server and REST API for the web dashboard (`/api/calls`, `/api/stats`, `/api/sessions`, `/api/session`, `/api/audit`, `/api/meta`).
- `internal/pidfile/`: daemon lifecycle and single-instance PID management.
- `web/`: Next.js (React + TypeScript) web dashboard with static export (`output: 'export'`) embedded into `internal/ui/dist/` and served natively by `chakshu ui`:
  - `web/lib/`: API client (`api.ts`), type definitions (`types.ts`), payload/duration/cost formatters (`format.ts`), and static client hash routing (`router.ts`).
  - `web/components/`: Modular dashboard components (`Header`, `MetricsBar`, `SessionList`, `SessionDetail`, `TraceList`, `TraceItem`, `CallsTable`, `AuditView`, `CallModal`).
  - `web/app/`: Root layout, global CSS design system with dark/light themes (`globals.css`), and main page (`page.tsx`).

## Build, Test, and Development Commands

- `go build ./cmd/chakshu` builds the CLI executable in the current directory.
- `go test ./...` runs all Go tests; run it after changes, and add tests alongside changed packages.
- `gofmt -w <changed.go>` formats Go source files.
- `go run ./cmd/chakshu daemon` starts the transcript tailing daemon.
- `go run ./cmd/chakshu logs 20` inspects formatted, unwrapped calls with status badges.
- `go run ./cmd/chakshu logs -f` or `go run ./cmd/chakshu tail` streams calls in real time.
- `go run ./cmd/chakshu stats` displays telemetry metrics, failure rates, and active durations.
- `go run ./cmd/chakshu audit` scans tool calls for security anomalies and dangerous operations.
- `go run ./cmd/chakshu import <path>` retroactively ingests past transcript files.
- `go run ./cmd/chakshu export --format json` exports telemetry records.
- `go run ./cmd/chakshu ui` starts the local web dashboard at `http://127.0.0.1:8080`.
- Next.js development:
  - `cd web && npm run dev` starts the Next.js hot-reloading dev server on `http://localhost:3000`.
  - `cd web && npm run build` compiles production static assets to `web/out/` and copies them to `internal/ui/dist/`.

## Coding Style & Naming Conventions

Use standard Go formatting and idioms: tabs as applied by `gofmt`, exported names in `PascalCase`, and unexported names in `camelCase`. Keep packages focused and prefer small interfaces; adapters should implement the existing `Adapter` contract. Avoid adding third-party dependencies for functionality already available in the standard library.

For the frontend, follow standard React/TypeScript best practices with modular functional components, explicit interface definitions in `types.ts`, and hash-based navigation for compatibility with static web exports.

## Testing Guidelines

Use Go's built-in `testing` package. Name test files `*_test.go` and test functions `Test...`. Cover parsing edge cases, wrapper unwrapping, short ID collision handling, home-dir collapsing, watcher offsets, store persistence, and security audit rules. Keep tests deterministic and avoid depending on personal agent logs or the user's home directory.

## Configuration & Data Safety

Runtime data and the PID file belong under `~/.chakshu/`; do not commit databases, transcript samples containing private content, or machine-specific paths. Chakshu is designed to read local logs and store local event metadata only.

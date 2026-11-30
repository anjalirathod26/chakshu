# Contributing to Chakshu

Thank you for your interest in contributing to Chakshu! We welcome contributions from both human developers and autonomous AI coding agents.

Chakshu is a local-first, privacy-preserving observability daemon, terminal monitor, security auditor, and web dashboard for AI coding agents.

---

## Code of Conduct

All contributors and participants are expected to adhere to the [Code of Conduct](CODE_OF_CONDUCT.md). Please report unacceptable behavior following our reporting guidelines.

---

## Development Prerequisites

- **Go**: 1.22 or newer (1.23+ recommended, repository uses Go 1.27 module definition)
- **Node.js**: 20.x or newer (for developing the embedded Next.js frontend in `web/`)
- **Git**: 2.30 or newer

---

## Getting Started

1. **Clone the repository:**
   ```bash
   git clone https://github.com/qdevmahesh/chakshu.git
   cd chakshu
   ```

2. **Verify Go build and tests:**
   ```bash
   go test ./...
   go build ./cmd/chakshu
   ```

3. **Verify web dashboard build:**
   ```bash
   cd web
   npm install
   npm run build
   cd ..
   ```

---

## Repository Structure & Guidelines

- `cmd/chakshu/main.go`: CLI entry point wiring all commands (`daemon`, `stop`, `reset`, `count`, `logs`, `tail`, `stats`, `audit`, `import`, `export`, `ui`).
- `internal/adapter/`: Per-agent transcript parsers (`Codex`, `ClaudeCode`, `Gemini`). Keep agent-specific parsing isolated inside its adapter and register new adapters through `internal/adapter/adapter.go`.
- `internal/watcher/`: Tails transcript log streams incrementally with transactional byte offsets.
- `internal/event/`: Core `ToolCall` and `SecurityEvent` schema.
- `internal/store/`: SQLite persistence (`modernc.org/sqlite`, zero CGO) for tool calls, security events, MCP configurations, skills, and file offsets.
- `internal/formatter/`: Terminal row formatting, command wrapper unwrapping, home-path collapsing, short session ID collision resolution, and ANSI color controls.
- `internal/audit/`: Security and safety anomaly detection (destructive commands, credential leaks, remote script execution, path traversal, attack chaining).
- `internal/incident/`: Incident management, agent process discovery (`chakshu ps`), and emergency controls (`chakshu kill`).
- `internal/mcp/`: Passive MCP server manifest discovery and security audits.
- `internal/skill/`: Local agent skill cataloging and prompt-injection auditing.
- `internal/policy/`: Security policy evaluation engine.
- `internal/stats/`: Telemetry aggregation, latency distributions, failure rates, model-wise metrics, and token cost estimation.
- `internal/importer/`: Retroactive transcript log file and directory ingestion.
- `internal/exporter/`: Telemetry export in structured JSON and CSV formats.
- `internal/ui/`: Embedded HTTP server and REST API for the web dashboard (`/api/calls`, `/api/stats`, `/api/sessions`, `/api/session`, `/api/audit`, `/api/meta`).
- `internal/pidfile/`: Single-instance daemon lifecycle and PID management.
- `web/`: Next.js 16 (React 19 + TypeScript) frontend statically exported to `internal/ui/dist/`.

---

## Coding Standards

### Go Backend
- Format code with `gofmt -w .`.
- Ensure code passes `go vet ./...`.
- Keep packages focused and avoid adding external third-party dependencies when standard library solutions suffice. The repository uses `modernc.org/sqlite` for pure Go, zero-CGO SQLite.
- All exported functions, structs, and interfaces must have clear Go doc comments.
- Follow Go conventions: tabs for indentation, `PascalCase` for exported identifiers, `camelCase` for unexported identifiers.

### Web Frontend (`web/`)
- Write modular functional components in `web/components/`.
- Maintain strict TypeScript type definitions in `web/lib/types.ts`.
- Format styling with standard utility classes in `web/app/globals.css`.
- Ensure hash-based client-side routing in `web/lib/router.ts` is preserved for static server compatibility.
- Ensure all builds pass `npm run build` and `npx tsc --noEmit`.

---

## Testing Guidelines

- Write unit tests alongside implementation code (`*_test.go`).
- Ensure all tests are deterministic and do not depend on the user's home directory or real external API keys. Use `t.TempDir()` and `t.Setenv()`.
- Run the full test suite before submitting pull requests:
  ```bash
  go test -race ./...
  ```

---

## Pull Request Guidelines

1. Create a feature branch: `git checkout -b feat/your-feature-name` or `fix/your-bug-fix`.
2. Follow conventional commit messages:
   - `feat: add new feature`
   - `fix: resolve bug`
   - `docs: update documentation`
   - `test: add unit tests`
   - `refactor: clean up implementation without changing behavior`
3. Verify all checks pass locally:
   ```bash
   make test
   make vet
   make fmt-check
   make web-build
   ```
4. Fill out the pull request template completely and link related issues.

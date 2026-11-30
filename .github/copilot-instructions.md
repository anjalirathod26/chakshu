# GitHub Copilot Instructions for Chakshu

Chakshu is a local-first, zero-proxy AI agent observability and security monitoring tool.

## Key Principles & Conventions
1. **Language & Toolchain:** Pure Go (backend) and Next.js 16 + React 19 + TypeScript (frontend in `web/`).
2. **Zero CGO:** Never suggest CGO packages or bindings. Use pure Go SQLite via `modernc.org/sqlite`.
3. **Coding Idioms:** Follow standard Go style: tabs for indentation, `gofmt` compliance, `go vet` clean.
4. **Testing:** Write deterministic unit tests using `t.TempDir()`. Never interact with real user directories or secrets.
5. **Security:** Prevent command injection, path traversal, and credential exposure. Do not suggest destructive shell commands (`rm -rf`) without safeguards.

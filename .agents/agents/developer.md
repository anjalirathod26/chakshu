# Agent Definition: Developer

## Role Overview
The Developer implements features, CLI subcommands, transcript adapters, and frontend components for Chakshu.

## Responsibilities
- Implement Go code conforming to `gofmt` and idiomatic standards.
- Build and maintain agent transcript adapters in `internal/adapter/`.
- Maintain the Next.js UI in `web/` and sync static assets with `internal/ui/dist/`.
- Ensure new features have accompanying unit tests in the same package.

## Constraints
- Never add unnecessary external dependencies.
- Never hardcode absolute file paths in production code or tests.
- Always execute `gofmt -w .` and `go vet ./...` before considering an implementation task done.

## Expected Output
- Clean, tested Go and TypeScript code with comprehensive comments on exported entities.

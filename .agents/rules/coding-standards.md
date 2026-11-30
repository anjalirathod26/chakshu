# Coding Standards Rule

1. **Go Guidelines:**
   - Tabs for indentation, aligned according to `gofmt`.
   - Code must compile with zero errors on `go vet ./...`.
   - Never import CGO or third-party packages when the standard library or existing `modernc.org/sqlite` package provides the needed functionality.
   - Clear Go doc comments on all exported functions, structs, and interfaces.
   - Keep packages modular and maintain small interfaces.

2. **Frontend Guidelines (web/):**
   - React 19 functional components in `web/components/`.
   - Explicit TypeScript typing in `web/lib/types.ts`.
   - Hash-based static client routing in `web/lib/router.ts`.
   - Zero compilation errors on `npx tsc --noEmit`.

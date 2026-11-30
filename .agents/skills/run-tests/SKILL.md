---
name: run-tests
description: Run the complete, deterministic Go and TypeScript test suites with race detection and coverage.
---

# Run Tests Skill

Use this skill whenever verifying changes across backend Go packages or frontend components.

## Procedure

1. **Run Go Unit Tests with Race Detector:**
   ```bash
   go test -v -race -count=1 ./...
   ```

2. **Check Package Test Coverage:**
   ```bash
   go test -cover ./...
   ```
   Ensure no package reports `[no test files]`.

3. **Validate Frontend Types and Tests:**
   ```bash
   cd web
   npx tsc --noEmit
   npm run build
   cd ..
   ```

4. **Verify Clean Exit:**
   All commands must exit with code `0`. Any failure must be investigated and resolved before committing.

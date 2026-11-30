# Workflow: Feature Development

Follow this standardized workflow when adding new features or subcommands to Chakshu:

```mermaid
flowchart TD
    A[Review Issue & Architecture] --> B[Create Feature Branch]
    B --> C[Implement Go / Web Changes]
    C --> D[Add Unit & Regression Tests]
    D --> E[Format & Vet Check]
    E --> F[Run Test Suite]
    F --> G[Update Documentation & Roadmap]
    G --> H[Open Pull Request]
```

## Step-by-Step Procedure

1. **Review Architecture & Scope:**
   - Consult `ARCHITECTURE.md` to identify affected packages (`cmd/chakshu`, `internal/store`, `internal/ui`, `web/`).
   - Confirm zero-CGO and local-only constraints.

2. **Branch Creation:**
   ```bash
   git checkout -b feat/<feature-name>
   ```

3. **Implementation & Tests:**
   - Write implementation code.
   - For backend changes, add unit tests in the same package (`*_test.go`).
   - For UI changes in `web/`, update `web/lib/types.ts` and test with `npm run build`.

4. **Quality Gates:**
   ```bash
   gofmt -w .
   go vet ./...
   go test -race ./...
   ```

5. **Documentation & Changelog:**
   - Update `CHANGELOG.md` under `[Unreleased]`.
   - Update `README.md` or `ARCHITECTURE.md` if CLI flags or endpoints were modified.

6. **Submit PR:**
   - Commit using Conventional Commits: `feat(scope): concise description`.
   - Complete all sections of the Pull Request template.

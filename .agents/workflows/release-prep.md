# Workflow: Release Preparation

Follow this workflow when preparing a production release of Chakshu:

```mermaid
flowchart TD
    A[Update Changelog & Versions] --> B[Run Full Test Matrix]
    B --> C[Verify Static Web Assets]
    C --> D[Compile Multi-Platform Binaries]
    D --> E[Human Approval for Tagging]
    E --> F[Create Release Tag]
```

## Step-by-Step Procedure

1. **Verify Quality Gates:**
   ```bash
   gofmt -w .
   go vet ./...
   go test -race ./...
   cd web && npm run build && cd ..
   ```

2. **Changelog Reconciliation:**
   - Move items from `[Unreleased]` in `CHANGELOG.md` into a new version header `[X.Y.Z] - YYYY-MM-DD`.
   - Ensure all user-facing changes and bug fixes are documented.

3. **Verify Clean Working Tree:**
   ```bash
   git status --short
   ```

4. **Human Approval:**
   - Request explicit approval from the maintainer before tagging or publishing a release.

5. **Tag & Release:**
   - Tag the release: `git tag -a vX.Y.Z -m "Release vX.Y.Z"`.
   - CI automated release workflow will compile multi-architecture binaries and generate release drafts.

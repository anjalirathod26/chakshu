# Workflow: Bug Fixing

Follow this workflow when diagnosing and fixing bugs in Chakshu:

```mermaid
flowchart TD
    A[Reproduce Issue] --> B[Write Failing Test]
    B --> C[Implement Minimal Fix]
    C --> D[Verify Test Passes]
    D --> E[Run Full Regression Suite]
    E --> F[Document in Changelog]
```

## Step-by-Step Procedure

1. **Reproduce & Isolate:**
   - Reproduce the bug using a minimal test case or synthetic transcript line.
   - Never write test files into real user directories; use `t.TempDir()`.

2. **Write Failing Test (TDD):**
   - Add a test in the relevant package reproducing the issue.
   - Confirm that the test fails as expected.

3. **Implement Fix:**
   - Make the minimal required modification to resolve the root cause.
   - Do not perform unrelated refactoring.

4. **Verify Fix:**
   - Confirm the new test passes.
   - Run the complete test suite to ensure no regressions:
     ```bash
     go test -race ./...
     ```

5. **Static Analysis & Formatting:**
   ```bash
   gofmt -w .
   go vet ./...
   ```

6. **Changelog & Commit:**
   - Add an entry under `Fixed` in `CHANGELOG.md`.
   - Commit with `fix(scope): concise description`.

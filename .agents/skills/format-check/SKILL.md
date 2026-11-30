---
name: format-check
description: Enforce Go code formatting, static analysis vetting, and verify working directory cleanliness.
---

# Format Check Skill

Use this skill before committing or opening pull requests to guarantee code compliance.

## Procedure

1. **Format Go Files:**
   ```bash
   gofmt -w .
   ```

2. **Verify Zero Unformatted Files:**
   ```bash
   test -z "$(gofmt -l .)"
   ```

3. **Run Static Analysis:**
   ```bash
   go vet ./...
   ```

4. **Verify Clean Git Status:**
   ```bash
   git status --short
   ```
   Ensure no untracked binaries or unwanted build artifacts remain staged.

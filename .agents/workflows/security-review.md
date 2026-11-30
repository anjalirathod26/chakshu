# Workflow: Security Review

Follow this workflow when auditing security risks, modifying detection rules, or reviewing contributions:

```mermaid
flowchart TD
    A[Inspect Audit Rules] --> B[Evaluate Threat Vector]
    B --> C[Verify Redaction Logic]
    C --> D[Test with Synthetic Transcripts]
    D --> E[Verify Incident Classification]
    E --> F[Ensure Zero Secret Leaks]
```

## Step-by-Step Procedure

1. **Threat Assessment:**
   - Review rule triggers in `internal/audit/audit.go` and `internal/audit/chainer.go`.
   - Ensure detection covers shell command chaining (`&&`, `||`, `;`, `|`), obfuscation (base64, reverse shells), and subshell execution.

2. **Credential Redaction Verification:**
   - Verify that all environment variable values, bearer tokens, and private keys match redaction filters (`RedactValue`).
   - Ensure secrets are replaced by categorized tokens (`[SECRET:...]`, `[AUTH:...]`) and never emitted verbatim in terminal logs or REST responses.

3. **Validation with Synthetic Logs & Configs:**
   - Test detection against sample attack sequences (e.g. `examples/threat-demo.jsonl`).
   - Validate MCP server auditing against example manifests (e.g. `examples/mcp.json`).
   - Ensure false positives on legitimate developer workflows (e.g. `git status`, `go test`) are minimized.

4. **Verify Emergency Controls:**
   - Confirm process controls in `internal/incident/process.go` strictly validate PID identity before issuing termination signals.

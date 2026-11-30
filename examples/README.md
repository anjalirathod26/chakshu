# Examples & Security Threat Fixtures

This directory contains synthetic fixtures and examples used for demonstration, security audits, and testing.

## Files

- **`threat-demo.jsonl`**: Synthetic transcript log simulating piped remote script execution (`curl | bash`) and destructive filesystem deletion (`rm -rf`) for testing `chakshu import` and `chakshu audit`.
- **`mcp.json`**: Synthetic Model Context Protocol (MCP) server manifest illustrating security audit detection rules:
  - **Untrusted commands**: Interactive shell with remote download script (`curl ... | bash`).
  - **Supply-chain exposure**: Unpinned package execution (`npx -y @modelcontextprotocol/server-github`).
  - **Exposed credentials**: Plaintext secrets in environment variables (`GITHUB_PERSONAL_ACCESS_TOKEN`, `API_SECRET`).
  - **Safe configurations**: Verified container execution (`postgres`) and local binary paths (`filesystem`).

## Testing with Examples

```bash
# Test transcript threat detection
chakshu import examples/threat-demo.jsonl
chakshu audit --level high

# Test MCP configuration auditing (from examples/ or workspace)
cd examples && chakshu audit-mcp
```

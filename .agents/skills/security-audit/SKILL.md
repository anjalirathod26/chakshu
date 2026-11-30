---
name: security-audit
description: Audit tool calls, MCP manifests, and skill instructions for destructive commands, credential exposure, and prompt injections.
---

# Security Audit Skill

Use this skill when auditing tool execution logs, inspecting MCP configs, or verifying SKILL files.

## Procedure

1. **Audit Recorded Tool Calls:**
   ```bash
   ./chakshu audit
   ./chakshu audit --level high
   ```

2. **Audit Local MCP Configurations:**
   ```bash
   ./chakshu audit-mcp
   ```
   Inspect results for unpinned packages, dangerous shell scripts (`curl | bash`), and plain-text API secrets.

3. **Audit Local Agent Skills:**
   ```bash
   ./chakshu audit-skills
   ```
   Verify SHA-256 hashes of skill files and identify prompt-injection or destructive directives.

4. **Review Tracked Incidents:**
   ```bash
   ./chakshu incidents
   ```

# Security Boundaries Rule

Agents operating within the Chakshu codebase must follow these mandatory security guardrails:

1. **Human Approval Gates:**
   - Any destructive action (deleting non-temporary files, dropping tables, wiping git history) strictly requires explicit human confirmation.
   - Any remote publishing (pushing commits, tagging releases, uploading packages) strictly requires human confirmation.

2. **Credential & Secret Protection:**
   - Never log, commit, or print private tokens, credentials, or SSH keys.
   - All sensitive text must be redacted with category tags (e.g., `[SECRET:AUTH_TOKEN]`).
   - Mock credentials used in tests must use standard synthetic placeholders (`ghp_test...`, `sk_test...`).

3. **Filesystem Boundaries:**
   - Production/daemon data belongs exclusively in `~/.chakshu/`.
   - Automated tests must exclusively use `t.TempDir()`. Never create test artifacts in `~` or the root workspace.

4. **Network & Proxy Restrictions:**
   - Chakshu is a passive log tailer. Never introduce active network proxies, intercepting MITM sockets, or external analytics endpoints.

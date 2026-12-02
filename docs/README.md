# Chakshu Documentation

Welcome to the Chakshu feature and architecture documentation.

## Core Interfaces
- **[Tool Calls & Execution Trace](TOOL_CALLS.md)** — Normalized `ToolCall` schema, command unwrapping, status resolution, short session IDs, and inspecting traces in CLI & UI.
- **[CLI Reference](CLI_REFERENCE.md)** — Complete reference for all `chakshu` commands, flags, environment variables, and terminal formatting.
- **[Web Dashboard Guide](WEB_DASHBOARD.md)** — Guide to the embedded Next.js UI (`chakshu ui`), hash routes, session cockpit subtabs, UX controls, and local REST API.

## Security & Governance
- **[Security Audit, Policy & Incident Response](SECURITY_AND_INCIDENTS.md)** — Real-time anomaly detection, cryptographic audit chaining, policy engine, incident management, `ps`, and `kill` emergency controls.
- **[Human Approval & Intervention Tracking](APPROVAL_TRACKING.md)** — Passive permission prompt tracking, lifecycle correlation, independent risk classification, and cross-session approval analytics.
- **[Supply-Chain Auditing (MCP, Skills & Plugins)](SUPPLY_CHAIN.md)** — Discovery, SHA-256 fingerprinting, and static security auditing for MCP servers, local skills, and installed plugins.

## Analytics & Intelligence
- **[Agent Memory & Context Analytics](MEMORY_ANALYTICS.md)** — 3-tier memory observability: working context window saturation, persistent rule token tax & conflict auditing, and OS process RAM.
- **[Skill Intelligence & Benchmarking Guide](SKILL_INTELLIGENCE_GUIDE.md)** — User guide for the 7 Skill Intelligence tabs, built-in benchmark templates, custom profiles/rules, comparisons, and opt-in LLM-as-a-Judge.
- **[Skill Intelligence Architecture](SKILL_INTELLIGENCE.md)** — Domain package structure, `chakshu-eval-v1.0` scoring math, SQLite entities, and REST API specification.

## Integrations & Data
- **[Agent Adapters, Telemetry, Import & Export](AGENTS_AND_TELEMETRY.md)** — Supported agents (`Codex`, `Claude Code`, `Gemini CLI / Antigravity`), incremental watcher checkpointing, token/cost telemetry, and JSON/CSV import & export.
- **[Architecture Specification](../ARCHITECTURE.md)** — High-level system architecture and component diagram.

# Change Graph Documentation

Index of product guides, architecture contracts, review-by-exception documentation, QA plans, and the historical `T01–T70` task archive.

## Product Guides
- [Project README](../README.md) — quick start, demo, CLI commands, model env vars, build & test commands, and repository layout.
- [Real-World OSS Demo Guide](DEMO.md) — curated Java/Spring commits with `git fetch --depth=2` commands to try Change Graph on real diffs.
- [Review by Exception](REVIEW-BY-EXCEPTION.md) — `protected` & `class` policies, circumvention guard, 3 dimensions of independence, `ProofBundle`, `changegraph ci`, `audit`, and `digest`.
- [PRD](PRD.md) — problem statement, local product scope, `FR01–FR26`, `NFR01–NFR08`, coverage semantics, and release readiness criteria (§12).
- [Keybindings](KEYBINDINGS.md) — complete keyboard map and portable fallback without Alt/mouse.

## Architecture & Contracts
- [Architecture & Contracts](CONTRACTS.md) — module boundaries, session lifecycle, and command contracts.
- [Go Design](GO-DESIGN.md) and [Go Execution Contracts](GO-EXECUTION.md) — Go idioms, single-module layout, SQLite/worker design, OpenRouter, MCP, and CGO/Tree-sitter.
- [Data Flow](DATA-FLOW.md) — separation of contracts from evidence gates.
- [CGL Grammar](cgl/grammar.md) and [JSON Schemas](schemas/) — policy authoring language and canonical IR.
- [Glossary](GLOSSARY.md) — domain terminology.

## Post-Manifest Specs & Plans (`docs/superpowers/`)
Slices designed and implemented beyond the initial `T01–T70` manifest:
- [Review Walk Design](superpowers/specs/2026-11-16-review-walk-design.md)
- [OpenRouter Startup Setup Design](superpowers/specs/2026-11-17-openrouter-setup-design.md)
- [One-Command Review Design](superpowers/specs/2026-11-24-one-command-design.md)
- [Side-by-Side Review Screen Design](superpowers/specs/2026-11-25-review-screen-design.md)
- *Review by Exception* implementation plans (`2026-12-07`, implemented):
  1. [Protected Artifacts & Execution Independence](superpowers/plans/2026-12-07-protected-artifacts-and-execution-independence.md)
  2. [Authorized Classes & Triage](superpowers/plans/2026-12-07-authorized-classes-and-triage.md)
  3. [Evidence Independence & Adequacy](superpowers/plans/2026-12-07-evidence-independence-and-adequacy.md)
  4. [Exception-First Review Screen](superpowers/plans/2026-12-07-exception-first-review-screen.md)
  5. [Proof-Carrying Evidence Bundle](superpowers/plans/2026-12-07-proof-carrying-evidence-bundle.md)
  6. [Post-Merge Audit & Behavioral Digest](superpowers/plans/2026-12-07-post-merge-audit-and-behavioral-digest.md)

## QA & Qualification
- [QA Plan](QA-PLAN.md) — `Q01–Q70` catalog, Given/When/Then scenarios, performance targets, and release gates.
- [Qualification Reports](qualification/) — recorded qualification status (`T02`, `T48`, `T52`, `T57`, `T58`, `T60`).
- [Traceability Matrix](TRACEABILITY.md) and [Review Resolution](REVIEW-RESOLUTION.md).

## Historical Task Archive (`T01–T70`) & Harness
All 70 baseline manifest cards have status `done` (see [autopilot-ledger](../handoffs/autopilot-ledger.md)). Planning artifacts remain available for reference:
- [Implementation Plan](IMPLEMENTATION-PLAN.md) and [TASK-MANIFEST.json](TASK-MANIFEST.json)
- [Harness & Roles](HARNESS.md), [Context Protocol](CONTEXT-PROTOCOL.md), [Context Audit](CONTEXT-AUDIT.md), [Handoff Contract](HANDOFF-CONTRACT.md)
- [Sources & Read Limits](SOURCES.md)
- Repository agent rules: [AGENTS.md](../AGENTS.md)

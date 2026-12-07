# Change Graph

**Local code review for Java/Spring repositories — combining a semantic change graph, a side-by-side before/after review screen, and *review by exception*.**

Change Graph takes two Git revisions, builds a deterministic change graph (intent, invariants, behavior, risks, open questions, and evidence), and opens an interactive terminal review screen. An LLM (via OpenRouter) can annotate and summarize the change; **humans own decisions and exception approvals**.

> A change graph is not proof that code is correct — it is a map of what needs attention and a carrier of verifiable evidence.

```text
Git (base..head)
  ├─► source/guard      protected artifacts, build/CI, disabled tests, dropped assertions
  ├─► source/java       AST index (Tree-sitter) + Spring / HTTP / SQL / Kafka detectors
  ├─► engine/triage     classification: auto_acceptable vs manual_review_required
  └─► review screen     change summary + category list + side-by-side code + decision form
        ├─► export / ci     proof-carrying JSON bundle (SHA + 3 independence checks)
        └─► audit / digest  post-merge sampling audits and cross-module drift summaries
```

---

## Quick Start (Demo)

No repository, API key, or model required:

```bash
go run ./cmd/changegraph demo
```

The screen opens directly on a line-aligned `before` / `after` code view (`Order.java` positioned at the first changed line containing `total`), with the category list on the left and a per-file risks/questions column.

| Key | Action |
| --- | --- |
| `↑` `↓` | Move selection in the list or scroll both code panes together |
| `Tab` / `Shift+Tab` | Cycle focus: list → file risks → code |
| `→` | Open the risks & questions column for the selected file |
| `←` | Close the risks column (on narrow `<80`-column terminals: toggle `before`/`after`) |
| `[` `]` | Switch category (`Cel`, `Zachowanie`, `Architektura`, `Dane`, `Kontrakty`, `Integracje`, `Runtime`, `Implementacja`, `Dowody`, `Ryzyka/Pytania`, `Coverage`) |
| `r` | Open the decision form without hiding the code |
| `q` / `Ctrl+C` | Quit |

### Try It on a Real Spring Diff

Shallow-fetch a single real commit from [`spring-projects/spring-petclinic`](https://github.com/spring-projects/spring-petclinic/commit/e0db9b184e028d41bcb626f3cbf03a942f67e104) (*"Enforce unique pet names per owner"* — `PetController.java`, 3 SQL schemas, concurrency tests, plus a real PostgreSQL `IF NOT EXISTS` bug fixed later in `88e37c15cf`). No JDK or Maven build required:

```bash
mkdir demo-petclinic && cd demo-petclinic
git init -q
git remote add origin https://github.com/spring-projects/spring-petclinic.git
git fetch -q --depth=2 origin e0db9b184e028d41bcb626f3cbf03a942f67e104
git checkout -q FETCH_HEAD

# Deterministic AST + Spring/SQL fact extraction (no API key needed; requires CGO build)
changegraph --repo . index --base HEAD~1 --head HEAD

# Full interactive review screen (uses OpenRouter key + model)
changegraph --repo .
```

More curated open-source scenarios (OpenAPI/JPA contracts, `digest`, and build/test guard escalations): **[docs/DEMO.md](docs/DEMO.md)**.

---

## Docker (Cross-Platform Demo)

The published image is a Linux binary built with CGO, so the same `docker run` works on Windows, macOS, and Linux. Docker Desktop (or another engine that runs Linux containers) is enough — Go and a C compiler stay on the build machine.

Image name: `<dockerhub-user>/changegraph` (the Docker Hub account in the `DOCKERHUB_USERNAME` repository secret).

```bash
# Built-in review screen. No repository and no API key.
docker run --rm -it <dockerhub-user>/changegraph demo
```

Mount the current directory at `/repo`. State stays in `/repo/.changegraph`, the same default as a local binary.

```bash
# macOS and Linux
docker run --rm -v "$PWD:/repo" <dockerhub-user>/changegraph index --base HEAD~1 --head HEAD
docker run --rm -v "$PWD:/repo" <dockerhub-user>/changegraph digest --base HEAD~10 --head HEAD
docker run --rm -it -v "$PWD:/repo" <dockerhub-user>/changegraph
```

```powershell
# Windows PowerShell. ${PWD} is required: $PWD: is not a valid variable reference.
docker run --rm -v "${PWD}:/repo" <dockerhub-user>/changegraph index --base HEAD~1 --head HEAD
docker run --rm -it -v "${PWD}:/repo" <dockerhub-user>/changegraph
```

Forward an OpenRouter key and model from the host when the interactive review should annotate a real diff:

```bash
docker run --rm -it \
  -e CHANGEGRAPH_OPENROUTER_API_KEY \
  -e CHANGEGRAPH_OPENROUTER_MODEL \
  -v "$PWD:/repo" \
  <dockerhub-user>/changegraph
```

A read-only mount cannot hold `/repo/.changegraph`. Point the state directory at a writable path inside the container:

```bash
docker run --rm -it -v "$PWD:/repo:ro" <dockerhub-user>/changegraph --state-dir /tmp/cg
```

Build the same image locally:

```bash
docker build -t changegraph .
docker run --rm -it changegraph demo
```

Publishing from GitHub Actions (tag `v*` or a manual run with **push** enabled) needs repository secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`. The token is a Docker Hub access token with write access. The workflow builds `linux/amd64` and `linux/arm64` on native runners and pushes one multi-arch manifest.

---

## Reviewing Your Own Repository

Git and a built `changegraph` binary are required. Automated change annotations use OpenRouter — provide an API key and model via environment variables or enter them on the `tui` startup screen (stored locally in `.changegraph/openrouter.json` with mode `0600`).

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
```

### One-Command Entry (Interactive Terminal)

```bash
changegraph
```

- When no session exists, runs `analyze` for the current range (`HEAD~1..HEAD` or `--base`/`--head`) and opens the review screen.
- When a session already exists, prompts on stderr (`Nowa analiza? [t/n]`): `t`/`tak`/`y`/`yes` starts a fresh analysis; `n`/`nie`/`no`/Enter opens the stored session.
- Outside a terminal, exits with `USAGE` (exit code `2`).

### Manual Workflow

```bash
changegraph init
changegraph analyze
changegraph tui --base HEAD~1 --head HEAD
```

Session state, checkpoints, and post-merge audits are stored in `<repo>/.changegraph` (override with `--state-dir`). Point to another repository with `--repo`.

### Model Environment Variables

| Variable | Description |
| --- | --- |
| `CHANGEGRAPH_OPENROUTER_API_KEY` | OpenRouter API key |
| `CHANGEGRAPH_OPENROUTER_MODEL` | Model identifier |
| `CHANGEGRAPH_OPENROUTER_ENDPOINT` | Optional API base URL (restricted to `openrouter.ai` or loopback) |
| `CHANGEGRAPH_MODEL_MAX_TOKENS` | Output token cap (default `2000` for annotations) |
| `CHANGEGRAPH_MODEL_TIMEOUT` | HTTP call timeout |
| `CHANGEGRAPH_BUDGET_LIMIT_MICROS` | Hard cost ceiling in micro-units |

---

## Review by Exception (Review the Checks Instead of Code)

Inspired by *Software Engineering After Human Comprehension? Review the Checks Instead of Code* (`arXiv:2612.01434v1`), Change Graph separates routine changes within authorized classes from exceptions that require human inspection:

- **Protected artifacts (`protected`) & circumvention guard (`internal/source/guard`)** — deterministically (no LLM, never executing repo code) detects edits to specs, verification tests, build/CI/test-discovery files, added `@Disabled`/`@Ignore` markers, dropped assertions, and modified `equals`/`hashCode`/`compareTo` methods.
- **Authorized classes (`class`) & reversibility (`reversibility`)** — `engine.TriageChange` classifies every change strictly from actual diff paths, graph facts, guard findings, and evidence (never from PR descriptions or agent claims). Every class requires an explicit `authorizedBy` owner, and `irreversible` classes must include pre-merge verification.
- **Three dimensions of evidence independence** — `authority` (check sourced from `BASE` or an external reference, not `HEAD`), `execution` (untouched build/CI and test harness), and `reasoning` (`correlated_reasoning` flagged when the same model family authored code and ran AI review), plus adequacy thresholds (such as `mutationScore`).
- **Proof-Carrying Evidence Bundle** — JSON exports can attach a deterministic `proofBundle` verified read-only by `changegraph ci` (exit code `6` when blocked or independence fails).
- **Post-merge `audit` & `digest`** — non-blocking sampling audits tracking the four escaped-defect root causes (`inadequate_check`, `wrong_spec`, `env_assumption_violated`, `verification_infra_failure`) alongside multi-commit hot-path and cross-boundary drift digests.

Full CGL syntax, policy examples, and CI exit codes: **[docs/REVIEW-BY-EXCEPTION.md](docs/REVIEW-BY-EXCEPTION.md)**.

---

## CLI Commands

Global flags: `--repo`, `--state-dir`.

| Command | Description |
| --- | --- |
| `changegraph` | Interactive terminal flow: analyze range and open the review screen |
| `demo` | Built-in review screen with no repository or API key required |
| `init` | Verify the Git repository and initialize the state directory |
| `analyze` | Record snapshot, open a session, and schedule local worker analysis |
| `tui` | Open the review screen for the stored session |
| `agent` | Build and emit the annotated change summary as JSON on stdout |
| `index` | Index changed Java files between two revisions (requires CGO) |
| `status` | Show session, snapshot, job, and feedback state |
| `feedback --target ID --verdict correct\|incorrect\|missing` | Record feedback on a specific claim |
| `export --output FILE --format json\|markdown\|cgl` | Deterministic session export (with optional `proofBundle`) |
| `validate --file EXPORT.json` | Check whether an export matches the current snapshot (`ARTIFACT_SHA`) |
| `ci --file REPORT.json --head SHA` | Read-only CI gate: verify HEAD SHA, policy gaps, and `proofBundle` integrity |
| `audit record` / `audit summary` | Persist and summarize non-blocking post-merge audits (SQLite) |
| `digest --base SHA --head SHA` | Multi-commit summary of hot paths and cross-module boundary drift |
| `resume` | Resume a saved analysis job from its checkpoint |
| `serve` | Run the local worker process until interrupted |
| `doctor` | Local diagnostic report (sends nothing over the network) |
| `mcp` | Semantic review API over stdio (MCP) |
| `version` | Print binary version |

Errors on stderr include a stable error code and a suggested next action (`next: ...`).

---

## Repository Layout

```text
cmd/changegraph/      CLI entrypoint, worker composition root, demo, and bare review command
internal/
  review/             canonical domain types (Graph, Node, Edge, Evidence, Provenance)
  definition/         CGL policy compiler (obligations, protected artifacts, authorized classes)
  source/             Git collector, Java AST indexer (Tree-sitter), detectors, and source/guard
  engine/             sessions, coverage, triage, adequacy, decisions, invalidation, and audits
  agent/              author-graph verifier and 3-dimension independence assessment
  walk/               base graph projection, diff alignment, model annotation, demo, and digest
  tui/                Bubble Tea v2 / Lip Gloss v2 review screen, triage banner, decision form
  presentation/       deterministic JSON/Markdown/CGL exports and ProofBundle builder
  cli/                Cobra commands, CI gate, audit, digest, and doctor
  adapters/           SQLite (sessions, budget, checkpoints, audits), OpenRouter, MCP stdio
  transport/localapi/ local HTTP API between CLI/TUI/MCP and the single-writer worker
  worker/             worker lifecycle and process locking
docs/                 product docs, contracts, review-by-exception guide, and implementation plans
build/                packaging config and release manifest schema
evals/                evaluation fixtures and qualification records
```

---

## Building and Testing

Requires Go 1.27.1 (see go.mod). Builds with CGO_ENABLED=0 (no C compiler required); Tree-sitter runs in WebAssembly via wazero. The compiled binary does not require Go or a JDK at runtime; Git is required to inspect revisions.

```bash
# Build (Linux / macOS)
go build -trimpath -o bin/changegraph ./cmd/changegraph

# Build (Windows PowerShell)
go build -trimpath -o bin\changegraph.exe .\cmd\changegraph

# Run tests
go test ./...

# Pure-Go guard detector without CGO
CGO_ENABLED=0 go test ./internal/source/guard -count=1
```

---

## Documentation

- [docs/DEMO.md](docs/DEMO.md) — real open-source Java/Spring demo diffs with shallow-fetch instructions
- [docs/REVIEW-BY-EXCEPTION.md](docs/REVIEW-BY-EXCEPTION.md) — `protected` & `class` policies, 3 independence dimensions, `ProofBundle`, `changegraph ci`, `audit`, and `digest`
- [docs/README.md](docs/README.md) — full documentation index
- [docs/PRD.md](docs/PRD.md) — functional requirements (`FR01–FR26`), coverage semantics, and release criteria
- [docs/CONTRACTS.md](docs/CONTRACTS.md) — module architecture and contracts
- [docs/KEYBINDINGS.md](docs/KEYBINDINGS.md) — complete keyboard map
- [AGENTS.md](AGENTS.md) — contributor and agent workflow rules for this repository

## Scope

Local single-user tool scoped to one repository per session. It never executes analyzed repository code, never edits source files, never merges pull requests, and sends no telemetry.

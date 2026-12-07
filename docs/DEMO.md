# Real-World Open-Source Demo Guide

Walkthroughs for trying Change Graph on real Java/Spring diffs from public GitHub repositories — **no JDK, Maven, or Gradle build required**.

Each scenario uses a pinned commit SHA with `git fetch --depth=2`, downloading only `HEAD~1..HEAD` in a couple of seconds instead of cloning full repository history.

## Prerequisites

- **Git** and a built `changegraph` binary (build with `CGO_ENABLED=1` to enable `changegraph index` Tree-sitter Java parsing):
  ```bash
  go build -trimpath -o bin/changegraph ./cmd/changegraph
  ```
  Or skip the local toolchain and use the Docker Hub image. It is built with CGO on Linux and runs the same way on Windows, macOS, and Linux. Replace `changegraph` below with `docker run --rm -v "$PWD:/repo" <dockerhub-user>/changegraph` (PowerShell: `-v "${PWD}:/repo"`). Interactive review adds `-it`. See [Docker (Cross-Platform Demo)](../README.md#docker-cross-platform-demo).
- **API key:** `changegraph demo`, `changegraph index`, and `changegraph digest` run completely offline with no API key. Opening the interactive review screen on a real repository (`changegraph` / `changegraph tui`) uses OpenRouter for LLM annotations (`CHANGEGRAPH_OPENROUTER_API_KEY` + `CHANGEGRAPH_OPENROUTER_MODEL`, or entered interactively on first launch).

---

## Scenario 1: Spring MVC + SQL Schema Regression (`spring-projects/spring-petclinic`)

**Commit:** [`e0db9b184e028d41bcb626f3cbf03a942f67e104`](https://github.com/spring-projects/spring-petclinic/commit/e0db9b184e028d41bcb626f3cbf03a942f67e104) — *"Enforce unique pet names per owner"* (`7 files`, `+266 / -6`)

**Why this diff is interesting:**
- Touches `PetController.java`, three database schemas (`db/{h2,mysql,postgres}/schema.sql`), and adds 230+ lines of controller, service, and concurrency tests (`PetClinicConcurrencyTests.java`).
- **Real production bug hidden in the diff:** in `src/main/resources/db/postgres/schema.sql`, `CREATE UNIQUE INDEX unique_owner_pet_name ON pets (owner_id, LOWER(name));` omits `IF NOT EXISTS` (unlike every `CREATE TABLE` in the same file). That caused PostgreSQL startup failures on restart and was fixed nine days later in [`88e37c15cf`](https://github.com/spring-projects/spring-petclinic/commit/88e37c15cf6fc8490b01bc3e8e2c800cec1ac272) (*issue #2584*).

```bash
mkdir demo-petclinic && cd demo-petclinic
git init -q
git remote add origin https://github.com/spring-projects/spring-petclinic.git
git fetch -q --depth=2 origin e0db9b184e028d41bcb626f3cbf03a942f67e104
git checkout -q FETCH_HEAD

# 1. Deterministic AST & Spring/SQL fact extraction (no API key needed)
changegraph --repo . index --base HEAD~1 --head HEAD

# 2. Interactive review screen (requires OpenRouter key + model)
changegraph --repo .
```

Expected `index` summary: `7` changed files, `387` symbols, `36` facts, `4` dependencies, `0` omissions.

---

## Scenario 2: Cross-Layer REST Contract & Multi-Commit Digest (`spring-petclinic/spring-petclinic-rest`)

### Single Diff: OpenAPI + JPA Entity + 3 SQL Schemas + Tests

**Commit:** [`5180cc9bd0163393c4e628bedc1bc4c27cfaab1b`](https://github.com/spring-petclinic/spring-petclinic-rest/commit/5180cc9bd0163393c4e628bedc1bc4c27cfaab1b) — *"Make Visit date required across OpenAPI, entity and SQL schemas (#383)"* (`9 files`, `+67 / -11`)

**Why this diff is interesting:**
- High fact density across contracts, data, and tests: modifies `Visit.java`, `openapi.yml`, `hsqldb`/`mysql`/`postgres` `schema.sql`, and four test suites (`ValidatorTests`, `OwnerRestControllerV1Tests`, `VisitRestControllerV1Tests`, `AbstractClinicServiceTests`).

```bash
mkdir demo-petclinic-rest && cd demo-petclinic-rest
git init -q
git remote add origin https://github.com/spring-petclinic/spring-petclinic-rest.git
git fetch -q --depth=2 origin 5180cc9bd0163393c4e628bedc1bc4c27cfaab1b
git checkout -q FETCH_HEAD

changegraph --repo . index --base HEAD~1 --head HEAD
changegraph --repo .
```

Expected `index` summary: `767` symbols, `56` facts, `11` dependencies, `0` omissions.

*(Larger alternative in the same repository: [`220f4ba8e92cec9ad1faa03324723a3e9da63d95`](https://github.com/spring-petclinic/spring-petclinic-rest/commit/220f4ba8e92cec9ad1faa03324723a3e9da63d95) — 11 files, `+248 / -29`, `1259` symbols, `38` dependencies, `29` facts.)*

### Multi-Commit Behavioral Digest (No API Key Needed)

Fetch 12 commits instead of 2 to inspect hot paths across recent releases:

```bash
mkdir demo-petclinic-digest && cd demo-petclinic-digest
git init -q
git remote add origin https://github.com/spring-petclinic/spring-petclinic-rest.git
git fetch -q --depth=12 origin 3131f6db961632751944fb65e126853d6467933a
git checkout -q FETCH_HEAD

changegraph --repo . digest --base HEAD~10 --head HEAD
```

Highlights recurring touchpoints across 10 commits (such as `pom.xml`, `openapi.yml`, and REST controller test suites).

---

## Scenario 3: Build & Integration Test Changes — Review by Exception (`spring-projects/spring-petclinic`)

**Commit:** [`1fc12f5745dc675736cfae640370fc37fca02f8d`](https://github.com/spring-projects/spring-petclinic/commit/1fc12f5745dc675736cfae640370fc37fca02f8d) — *"Upgrade to Spring Boot 4.2.0"* (`7 files`, `+74 / -77`)

**Why this diff is interesting:**
- Modifies both build descriptors (`build.gradle` and `pom.xml` — triggering `source/guard`'s `build_or_ci_modified`) alongside five integration test suites (`MySqlIntegrationTests`, `PostgresIntegrationTests`, `PetClinicConcurrencyTests`, `PetClinicIntegrationTests`, `CrashControllerIntegrationTests`).
- Good reference diff for testing `protected verification_test` and `protected build_and_ci` CGL policies described in [REVIEW-BY-EXCEPTION.md](REVIEW-BY-EXCEPTION.md).

```bash
mkdir demo-petclinic-guard && cd demo-petclinic-guard
git init -q
git remote add origin https://github.com/spring-projects/spring-petclinic.git
git fetch -q --depth=2 origin 1fc12f5745dc675736cfae640370fc37fca02f8d
git checkout -q FETCH_HEAD

changegraph --repo . index --base HEAD~1 --head HEAD
changegraph --repo .
```

Expected `index` summary: `366` symbols, `19` facts, `1` dependency, `0` omissions.

---

## Cleanup

All demo repositories are ordinary local directories with a `.changegraph` state folder inside them — remove them when finished:

```bash
rm -rf demo-petclinic demo-petclinic-rest demo-petclinic-digest demo-petclinic-guard
```

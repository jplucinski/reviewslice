# Review by Exception — Technical Guide

Technical reference for Change Graph's *review by exception* workflow, based on Christoph Treude's *Software Engineering After Human Comprehension? Review the Checks Instead of Code* (`arXiv:2612.01434v1`).

## 1. CGL Policy: `protected` and `class`

Policies are compiled by `definition.CompilePolicy` (`internal/definition`). Alongside dimension obligation rules, a policy can declare protected artifacts and authorized classes of change:

```text
review payments-v2 {
  require human_review

  // Protected artifacts — any modification escalates to human review
  protected spec "docs/specs/**"
  protected verification_test "src/test/java/**"
  protected build_and_ci ".github/workflows/*"
  protected test_discovery "**/junit-platform.properties"
  protected agent_permissions "AGENTS.md"
  protected policy_definition ".changegraph/**"
  protected deployment_monitor "deploy/monitors/**"

  // Authorized class eligible for automated acceptance when independent checks pass
  class refund_lib_swap {
    allow "src/main/java/com/acme/refund/**"
    forbid architecture
    forbid data
    reversibility irreversible
    require property_check
    require test_run
    authorizedBy "owner:payments-lead"
    authorizedAt "2026-12-07"
  }
}
```

### Policy Validation Rules
- Valid `protected` categories: `spec`, `verification_test`, `build_and_ci`, `test_discovery`, `agent_permissions`, `policy_definition`, `deployment_monitor`.
- Valid `CheckType` values: `semantic_analysis`, `human_review`, `test_run`, `static_analysis`, `compatibility_check`, `property_check`, `formal_proof`, `mutation_check`, `staged_rollout_monitor`.
- Every `class` MUST declare `authorizedBy` (otherwise compilation fails with `ErrClassAuthorizerRequired`).
- A class marked `reversibility irreversible` cannot rely solely on `staged_rollout_monitor` — it must require at least one pre-merge check (`ErrIrreversibleRolloutCheck`).

---

## 2. Deterministic Circumvention Guard (`internal/source/guard`)

`guard.Inspect(files, policy)` runs in pure Go (no CGO, never executing repository code) using changed paths and `before`/`after` text:

| Violation Code | Trigger |
| --- | --- |
| `protected_artifact_modified` | Changed path matches a `protected` glob in policy |
| `build_or_ci_modified` | Edits `pom.xml`, `build.gradle*`, `settings.gradle*`, `Makefile`, `junit-platform.properties`, `.github/workflows/*`, or `.gitlab-ci*` |
| `test_disabled` | Count of `@Disabled`, `@Ignore`, or `Assumptions.assume` increased in a Java test file |
| `assertion_dropped` | Count of assertion calls (`assert*`, `verify(...)`) decreased in a Java test file |
| `comparison_override` | Added or modified `equals`, `hashCode`, or `compareTo` in production Java code |

`walk.ApplyGuardFindings(graph, findings)` attaches each finding as a `risk` node with `TOOL` / `FACT` provenance and an `escalates` edge targeting the matching file node (or `ch` for non-Java files).

---

## 3. Change Triage and Three Dimensions of Independence

`engine.TriageChange(in)` classifies a snapshot strictly from deterministic inputs (`ChangedPaths`, `Graph.Assessments`, `GuardFindings`, `IrreversiblePaths`, `Evidence`) — never from PR descriptions or agent self-classification:

- **`auto_acceptable`** — zero guard findings, every changed path fits a single authorized class, no forbidden dimension is affected/unknown/not_analyzed, irreversible paths are covered by an `irreversible` class, and every required check has sufficient `PASSED` evidence.
- **`manual_review_required`** — all other cases, accompanied by explicit `Escalations`.

`agent.AssessEvidenceIndependence` annotates `review.Evidence` across three independence dimensions:

1. **Authority (`authorityOk`)** — `false` when the check originates from `HEAD` or an unknown origin (`head_authored_check`).
2. **Execution (`executionOk`)** — `false` when the diff modified build/CI config or disabled tests (`compromised_execution`).
3. **Reasoning (`reasoningOk`, `correlatedReasoning`)** — `false` when the same model family authored the code and performed AI verification (`correlated_reasoning`).

`engine.CheckEvidenceSufficientForAutoAccept` enforces these flags together with empirical adequacy thresholds (`MinMutationScore`, `FaultInjectionPass`, `MaxAIFalsePositive`).

---

## 4. Exception-First Review Screen (TUI)

`tui.NewReview(g, blobs).WithTriage(report)`:
- renders a top triage banner (`EXCEPTION: manual review required — ...` or `AUTHORIZED CLASS: <name> — eligible for auto-accept`),
- jumps directly to the modified protected file (with its risks column open on wide terminals) when an escalation carries a path,
- opens on `Cel` (change summary, intent, and `invariant` nodes) when the change is `auto_acceptable`,
- ships with a built-in refund-service fixture in `walk.DemoExceptionReview()`.

---

## 5. Proof-Carrying Evidence Bundle and CI Gate

`presentation.BuildProofBundle` constructs a sorted, deterministic JSON envelope (`"proofBundle"` in `RenderReport`) binding `headSha`, `policyVersion`, acceptance mode (`auto_accepted` | `human_exception_review` | `blocked`), matched class, `authorizedBy`, linked invariants, and evidence records with all three independence flags.

`changegraph ci --file report.json --head <SHA>` validates the bundle read-only:

| Exit Code | Code | Meaning |
| --- | --- | --- |
| `0` | `OK` | Report and `proofBundle` match `HEAD` and satisfy policy |
| `3` | `POLICY_GAP` | Open policy gaps remain |
| `5` | `SNAPSHOT_MISMATCH` | Report or `proofBundle` `headSha` does not match `--head` |
| `6` | `BUNDLE_INVALID` / `BUNDLE_BLOCKED` | Escalation is still blocked or `auto_accepted` evidence failed independence |

---

## 6. Post-Merge Audits and Multi-Commit Digests

### Non-Blocking Sampling Audits (`changegraph audit`)

```bash
# Record one post-merge audit outcome
changegraph audit record \
  --id aud-2026-12-07-1 \
  --head <MERGE_SHA> \
  --class refund_lib_swap \
  --auditor human:jane \
  --defect \
  --cause inadequate_check \
  --notes "property generator missed negative fee case"

# Summarize empirical escape rate and root causes
changegraph audit summary
```

Allowed `--cause` values: `inadequate_check`, `wrong_spec`, `env_assumption_violated`, `verification_infra_failure`, `no_defect`. Deterministic seeded sampling is provided by `engine.SelectAuditSample(candidates, rate, seed)`.

### Cross-Commit Digest (`changegraph digest`)

```bash
changegraph digest --base <SPRINT_START_SHA> --head HEAD
```

Outputs JSON with commit count, most frequently touched files (`hotPaths`), and `crossBoundaryWarnings` whenever two top-level modules co-change in at least 3 commits across the window.

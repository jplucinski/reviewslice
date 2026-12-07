# Review by Exception — przewodnik techniczny

Przewodnik po mechanizmach *review by exception* w Change Graph, opartych na modelu z pracy Ch. Treudego (*Software Engineering After Human Comprehension? Review the Checks Instead of Code*, `arXiv:2612.01434v1`).

## 1. Polityka CGL: `protected` i `class`

Politykę kompiluje `definition.CompilePolicy` (`internal/definition`). Obok dotychczasowych reguł wymiarów obsługuje chronione artefakty oraz autoryzowane klasy zmian:

```text
review payments-v2 {
  require human_review

  // Artefakty chronione — ich modyfikacja zawsze eskaluje do człowieka
  protected spec "docs/specs/**"
  protected verification_test "src/test/java/**"
  protected build_and_ci ".github/workflows/*"
  protected test_discovery "**/junit-platform.properties"
  protected agent_permissions "AGENTS.md"
  protected policy_definition ".changegraph/**"
  protected deployment_monitor "deploy/monitors/**"

  // Klasa zmian dopuszczona do automatycznej akceptacji po przejściu niezależnych checków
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

### Reguły walidacji polityki
- Dozwolone kategorie `protected`: `spec`, `verification_test`, `build_and_ci`, `test_discovery`, `agent_permissions`, `policy_definition`, `deployment_monitor`.
- Dozwolone typy `CheckType`: `semantic_analysis`, `human_review`, `test_run`, `static_analysis`, `compatibility_check`, `property_check`, `formal_proof`, `mutation_check`, `staged_rollout_monitor`.
- Każda klasa `class` musi zawierać `authorizedBy` (w przeciwnym razie `ErrClassAuthorizerRequired`).
- Klasa z `reversibility irreversible` nie może opierać się wyłącznie na `staged_rollout_monitor` — musi wymagać co najmniej jednego checku przed merge'em (`ErrIrreversibleRolloutCheck`).

---

## 2. Deterministyczny detektor obejść (`internal/source/guard`)

`guard.Inspect(files, policy)` działa w czystym Go (bez CGO i bez uruchamiania kodu repozytorium) na podstawie zmienionych ścieżek oraz tekstu `przed`/`po`:

| Kod naruszenia | Co wykrywa |
| --- | --- |
| `protected_artifact_modified` | Ścieżka pasuje do reguły `protected` z polityki |
| `build_or_ci_modified` | Zmiana w `pom.xml`, `build.gradle*`, `settings.gradle*`, `Makefile`, `junit-platform.properties`, `.github/workflows/*`, `.gitlab-ci*` |
| `test_disabled` | Wzrost liczby `@Disabled`, `@Ignore` lub `Assumptions.assume` w testach Java |
| `assertion_dropped` | Spadek liczby wywołań asercji (`assert*`, `verify(...)`) w testach Java |
| `comparison_override` | Dodanie lub modyfikacja `equals`, `hashCode` albo `compareTo` w kodzie produkcyjnym Java |

Funkcja `walk.ApplyGuardFindings(graph, findings)` dopisuje każde naruszenie jako węzeł `risk` z proweniencją `TOOL` / `FACT` i krawędzią `escalates` do pliku (lub do `ch`).

---

## 3. Triage zmian i trzy wymiary niezależności

`engine.TriageChange(in)` klasyfikuje zmianę wyłącznie z deterministycznych faktów (`ChangedPaths`, `Graph.Assessments`, `GuardFindings`, `IrreversiblePaths`, `Evidence`) — bez odczytu opisu PR czy samooceny agenta:

- **`auto_acceptable`** — brak naruszeń `guard`, wszystkie zmienione ścieżki mieszczą się w jednej autoryzowanej klasie, żaden zakazany wymiar nie jest dotknięty ani `unknown`, ścieżki nieodwracalne są w klasie `irreversible`, a każdy wymagany check ma niezależny dowód `PASSED`.
- **`manual_review_required`** — każdy inny przypadek, z pełną listą `Escalations`.

`agent.AssessEvidenceIndependence` ocenia trzy wymiary niezależności na `review.Evidence`:

1. **Authority (`authorityOk`)** — `false`, gdy check pochodzi z `HEAD` lub ma nieznane pochodzenie (`head_authored_check`).
2. **Execution (`executionOk`)** — `false`, gdy diff zmodyfikował build/CI lub wyłączył testy (`compromised_execution`).
3. **Reasoning (`reasoningOk`, `correlatedReasoning`)** — `false`, gdy ta sama rodzina modeli wygenerowała kod i przeprowadziła weryfikację AI (`correlated_reasoning`).

`engine.CheckEvidenceSufficientForAutoAccept` dodatkowo egzekwuje progi adekwatności (`MinMutationScore`, `FaultInjectionPass`, `MaxAIFalsePositive`).

---

## 4. Ekran wyjątków w TUI

`tui.NewReview(g, blobs).WithTriage(report)`:
- wyświetla na górze baner z wynikiem triage (`EXCEPTION: manual review required — ...` albo `AUTHORIZED CLASS: <nazwa> — eligible for auto-accept`),
- przy eskalacji ze wskazaną ścieżką otwiera od razu zmodyfikowany plik chroniony z otwartą kolumną ryzyk,
- przy `auto_acceptable` otwiera widok na kategorii `Cel` (zmiana, intencja i węzły `invariant`),
- udostępnia gotowy fixture serwisu refundów w `walk.DemoExceptionReview()`.

---

## 5. Proof-Carrying Evidence Bundle i bramka CI

`presentation.BuildProofBundle` tworzy deterministyczną kopertę JSON (`"proofBundle"` w `RenderReport`), która wiąże `headSha`, `policyVersion`, tryb akceptacji (`auto_accepted` | `human_exception_review` | `blocked`), klasę, `authorizedBy`, listę inwariantów i dowody z flagami trzech niezależności.

`changegraph ci --file raport.json --head <SHA>` (read-only) weryfikuje kopertę:

| Kod wyjścia | Kod | Znaczenie |
| --- | --- | --- |
| `0` | `OK` | Raport i `proofBundle` zgodne z `HEAD` i polityką |
| `3` | `POLICY_GAP` | Otwarte luki polityki |
| `5` | `SNAPSHOT_MISMATCH` | `headSha` raportu lub `proofBundle` różni się od `--head` |
| `6` | `BUNDLE_INVALID` / `BUNDLE_BLOCKED` | Zablokowana eskalacja albo niespełnione warunki niezależności dla `auto_accepted` |

---

## 6. Audyty po merge'u i wielocommitowy digest

### Nieblokujący audyt próbki (`changegraph audit`)

```bash
# Zapis wyniku audytu po merge'u
changegraph audit record \
  --id aud-2026-12-07-1 \
  --head <MERGE_SHA> \
  --class refund_lib_swap \
  --auditor human:jane \
  --defect \
  --cause inadequate_check \
  --notes "generator property-based pominął ujemną opłatę"

# Podsumowanie wskaźnika ucieczek i podziału na przyczyny
changegraph audit summary
```

Dozwolone wartości `--cause`: `inadequate_check`, `wrong_spec`, `env_assumption_violated`, `verification_infra_failure`, `no_defect`. Deterministyczne próbkowanie udostępnia `engine.SelectAuditSample(candidates, rate, seed)`.

### Przegląd przekrojowy (`changegraph digest`)

```bash
changegraph digest --base <SPRINT_START_SHA> --head HEAD
```

Zwraca JSON z liczbą commitów, najczęściej zmienianymi plikami (`hotPaths`) oraz ostrzeżeniami `crossBoundaryWarnings`, gdy pary modułów są wspólnie zmieniane w co najmniej 3 commitach w oknie.

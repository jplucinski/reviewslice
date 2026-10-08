# CGL v1 — zamknięta gramatyka i mapa na IR

Wersja dokumentu: **1.0** (karta T08). Normatywny kontekst architektury: [CONTRACTS.md §6](../CONTRACTS.md). Typy IR: pakiet `internal/review` (T05/T06). Parser, kompilator i formatter implementuje T09/T10; ten dokument **nie wykonuje** wejścia.

## Cel (FR03)

CGL jest językiem semantycznego authoringu. Kompilator ma produkować ten sam `review.Graph` co import JSON. Formatter zachowuje semantykę IR (nie pozycję komentarzy ani białe znaki). Język nie uruchamia kodu, nie importuje modułów wykonywalnych i nie ewaluuje wyrażeń.

## Dokument

```text
document := "cgl" VERSION change
change   := "change" ID "{" declaration* "}"
```

- `VERSION` to literał `1` w v1 (major); nieobsługiwany major jest błędem kompilacji z lokalizacją, nie cichą migracją.
- `ID` identyfikuje węzeł `change` oraz krawędzie (`edge`); duplikat `ID` w jednym dokumencie jest odrzucony.
- Komentarze: od `//` do końca linii lub `/*` … `*/`. Kompilator ignoruje je; formatter może je usunąć lub przenieść bez zmiany semantyki.

## Deklaracje

```text
declaration := metadata | node | edge | assessment | review
metadata    := "metadata" "{" property* "}"
node        := NODETYPE ID (":" SUBTYPE)? "{" property* "}"
edge        := ID RELATION ID
assessment  := "assess" "{" (DIMENSION STATUS)* "}"
review      := "review" ID "{" requirement* "}"
requirement := "require" CHECKTYPE
             | "depth" DEPTH
             | "actual" CHECKTYPE REVIEW_STATUS
```

### Zamknięte słowa kluczowe

Poza produkcjami powyżej dozwolone są wyłącznie:

| Kategoria | Tokeny |
| --- | --- |
| Struktura | `cgl`, `change`, `metadata`, `assess`, `review`, `require`, `depth`, `actual` |
| Typy węzłów (`NODETYPE`) | `change`, `intent`, `behavior`, `invariant`, `architecture`, `data`, `contract`, `integration`, `runtime`, `implementation`, `evidence`, `risk`, `question`, `decision` |
| Relacje (`RELATION`) | patrz § Relacje |
| Wymiary (`DIMENSION`) | `behavior`, `architecture`, `data`, `contracts`, `integrations`, `runtime` |
| Status wpływu (`STATUS`) | `affected`, `unaffected`, `unknown`, `not_analyzed` |
| Provenance / strona | `provenance`, `authorKind`, `authorId`, `createdAt`, `runId`, `modelId`, `promptVersion`, `schemaVersion`, `status`, `snapshot`, `repoId`, `baseSha`, `headSha`, `dirtyContentHash`, `side`, `BASE`, `HEAD` |
| Source ref | `before`, `after`, `sourceRefs`, `path`, `symbolId`, `startLine`, `endLine`, `contentHash` |
| Pola węzła | `title`, `summary`, `kind`, `executionId`, `outcome`, `flow`, `subtype` |
| Evidence outcome | `NOT_RUN`, `PASSED`, `FAILED`, `UNKNOWN`, `STALE` |
| Author kind | `HUMAN`, `AGENT`, `TOOL` |
| Provenance status | `FACT`, `INTERPRETATION`, `HYPOTHESIS`, `UNKNOWN` |
| Review status w `actual` | `missing`, `partial`, `satisfied`, `stale`, `waived` |
| Głębokość (`DEPTH`) | `shallow`, `standard`, `deep` (wartości polityki v1) |
| Typ sprawdzenia (`CHECKTYPE`) | identyfikator polityki: `human_review`, `test_run`, `static_analysis`, `compatibility_check`, `semantic_analysis` |

Nieznany keyword (np. `import`, `include`, `exec`, `run`, `using`) daje **diagnostykę** z linią i kolumną; kompilator go nie ignoruje.

### Zakaz wykonywalnych importów

CGL v1 **nie** ma dyrektyw `import`, `include`, `use`, `plugin`, `eval`, `shell`, `exec` ani ścieżek do skryptów. Odwołanie do kodu odbywa się wyłącznie przez `sourceRefs` / `before` / `after` wskazujące pliki w snapshotcie Git — bez uruchamiania.

## Literały i Unicode

### String

- Otoczenie: podwójny cudzysłów `"…"`.
- Escape w v1: `\\`, `\"`, `\n`, `\r`, `\t`, `\u{XXXX}` (dokładnie cztery cyfry szesnastkowe w nawiasach klamrowych).
- Surowe znaki Unicode (np. `„review”`, emoji, CJK) są dozwolone wewnątrz cudzysłowów bez escape.
- Wieloliniowy tekst: sekwencja `\n` w stringu lub wiele sąsiednich stringów sklejanych przez kompilator (T09) do jednego pola IR.

### Identyfikatory

- `ID`: `[a-zA-Z][a-zA-Z0-9_-]*` (węzły, krawędzie, review policy id).
- `SUBTYPE`: ten sam alfabet (np. `runtime : concurrency`).

### Enumy

Wartości w tabelach powyżej muszą być dokładnie jak w JSON IR (`review.Graph`); inna pisownia jest błędem walidacji.

## Właściwości węzłów

Kompilator mapuje klucze kontekstowe na pola `review.Node`, `review.Evidence` itd. i odrzuca niedozwolone pary (typ, klucz).

| NODETYPE | Dozwolone właściwości (v1) | IR |
| --- | --- | --- |
| `change` | `title`, `summary`, `provenance`, `sourceRefs` | `Node` type `change` |
| `intent` | j.w. | `intent` |
| `behavior` | + `before`, `after`, `flow` | `behavior` |
| `invariant` | + `before`, `after` | `invariant` |
| `architecture`, `data`, `contract`, `integration` | `title`, `summary`, `provenance`, `sourceRefs` | odpowiedni `NodeType` |
| `runtime` | + opcjonalny `subtype` (`concurrency`, `transaction`, …) | `runtime` + `Subtype` |
| `implementation` | + `before`, `after` | `implementation` |
| `evidence` | `kind`, `outcome`, `executionId`, `sourceRefs`, `provenance` | rozszerzenie węzła `evidence` |
| `risk`, `question`, `decision` | `title`, `summary`, `provenance`, `sourceRefs` | odpowiedni typ |

`before` / `after` / element `sourceRefs` mają postać zagnieżdżonego bloku `{ property* }` z polami `SourceRef` (strona `BASE` dla `before`, `HEAD` dla `after` — wymuszane w `review.ValidateStructure`).

`flow` jest listą stringów (`KEY "[" string* "]"`) opisującą kroki zachowania; mapuje na pole pomocnicze w kompilatorze (summary/flow), nie na wykonanie.

### Provenance (skrót)

```text
provenance {
  authorKind HUMAN
  authorId "reviewer-1"
  createdAt "2026-10-08T12:00:00Z"
  schemaVersion "1.0"
  status INTERPRETATION
  snapshot {
    repoId "acme/payments"
    baseSha "aaa…"
    headSha "bbb…"
  }
}
```

## Relacje

Kanoniczne relacje (snake_case, dokładnie jak w IR `review.Relation`):

`motivates`, `implements`, `affects`, `depends_on`, `calls`, `publishes`, `consumes`, `requires`, `constrains`, `verifies`, `supports`, `contradicts`, `mitigates`, `raises_question`, `traces_to`

Składnia krawędzi: `fromId RELATION toId` — trzy tokeny (`RELATION` bez cudzysłowów, snake_case). Pole `review.Edge.ID` wypełnia kompilator (deterministyczne `edge-<from>-<relation>-<to>` w T09).

### Semantyka (v1)

| Relacja | Typowy kierunek (from → to) |
| --- | --- |
| `motivates` | `intent` → `change` |
| `implements` | `implementation` → `behavior` |
| `affects` | dowolny semantyczny → `behavior` / `data` / … |
| `depends_on` | `implementation` → `implementation` / `integration` |
| `calls` | `implementation` → `implementation` |
| `publishes` / `consumes` | `integration` ↔ `contract` |
| `requires` | `behavior` → `invariant` |
| `constrains` | `invariant` → `behavior` |
| `verifies` | `evidence` → `behavior` / `invariant` / `contract` |
| `supports` / `contradicts` | dowolne twierdzenia |
| `mitigates` | `implementation` → `risk` |
| `raises_question` | dowolny → `question` |
| `traces_to` | węzeł semantyczny → `implementation` lub `evidence` |

### Aliasy relacji (odrzucone)

Zapis historyczny `implements-by`, `implemented_by`, `implementsBy` **nie** jest aliasem w v1. Kompilator zwraca błąd z sugestią użycia `implements` (kierunek: implementation → behavior). Migracja starych dokumentów wymaga jawnej edycji, nie automatycznego mapowania.

## Ocena wpływu (`assess`)

Blok na poziomie `change` uzupełnia `review.Graph.Assessments` — **wszystkie sześć** wymiarów obowiązkowych musi być obecnych po kompilacji (lub diagnostyka `missing_assessment_dimension`):

`behavior`, `architecture`, `data`, `contracts`, `integrations`, `runtime`

Przykład:

```cgl
assess {
  behavior affected
  architecture unaffected
  data affected
  contracts unaffected
  integrations unknown
  runtime not_analyzed
}
```

## Obowiązki review (`review`)

Deklaracja `review` wiąże `ReviewRequirement` z polityką (`review` ID = `policyVersion` / identyfikator zestawu):

```cgl
review payments-v1 {
  require human_review
  require test_run
  depth deep
  actual test_run missing
}
```

- `require` dodaje wymaganie; `depth` ustawia `requiredDepth`; `actual` mapuje bieżący `RequirementResult` (status review, nie zastępuje `Evidence.outcome` bez `executionId`).

## Metadane dokumentu

```cgl
metadata {
  graphId "g-pay-001"
  schemaVersion "1.0"
  completeness "partial"
  policyVersion "payments-v1"
}
```

Mapowanie na pola `review.Graph` (`graphId`, `schemaVersion`, `completeness`) oraz snapshot z kontekstu kompilacji.

## Mapa na IR (skrót)

| Konstrukcja CGL | Typ IR |
| --- | --- |
| `cgl 1` + `change` | `review.Graph` korzeń |
| `node` deklaracje | `[]review.Node` |
| `edge` | `[]review.Edge` |
| `assess` | `[]review.Assessment` |
| `review` | `[]review.ReviewRequirement` + opcjonalnie `RequirementResult` z `actual` |
| `metadata` | pola grafu + kontekst snapshotu |
| `before` / `after` | `*review.SourceRef` na węźle |

Eksport kontraktu dla konsumentów: `T08:contract` → ten plik, sekcje „Formalna gramatyka”, „Relacje”, „Dwanaście przykładów kanonicznych” (fixture `ex-12-payment` dla T09).

---

## Dwanaście przykładów kanonicznych

Każdy przykład jest samodzielnym dokumentem CGL v1. Kompilator (T09) musi dać stabilne `nodes`/`edges` zgodne z opisem IR.

### ex-01 — minimalny change

```cgl
cgl 1
change ch-min {
  title "Minimal change shell"
  summary "Empty semantic shell for bootstrap."
}
```

**IR:** jeden węzeł `change`; brak krawędzi; assessments uzupełniane domyślnie przez kompilator lub wymagane w pełnym dokumencie (ex-10).

### ex-02 — metadata

```cgl
cgl 1
change ch-meta {
  metadata {
    graphId "g-02"
    schemaVersion "1.0"
    completeness "partial"
  }
  title "Graph metadata"
}
```

**IR:** `GraphID`, `SchemaVersion`, `Completeness` na grafie.

### ex-03 — intent motivates change

Składnia krawędzi: `fromId RELATION toId` (trzy tokeny). Id `review.Edge.ID` generuje kompilator deterministycznie (T09).

```cgl
cgl 1
change ch-1 {
  title "Idempotent payment capture"
  intent i1 {
    title "Reduce duplicate charges"
    summary "Users see double capture on retry."
  }
  i1 motivates ch-1
}
```

**IR:** węzeł `intent` + korzeń `change` (`ch-1`); jedna krawędź `motivates` z `i1` do `ch-1`.

### ex-04 — behavior z before/after

```cgl
cgl 1
change ch-ba {
  behavior pay-capture {
    title "Capture funds"
    summary "POST /payments/{id}/capture"
    before {
      side BASE
      path "src/PaymentService.java"
      startLine 40
      endLine 55
      contentHash "sha256:base…"
      snapshot { repoId "acme/pay" baseSha "aaa" headSha "bbb" }
    }
    after {
      side HEAD
      path "src/PaymentService.java"
      startLine 40
      endLine 68
      contentHash "sha256:head…"
      snapshot { repoId "acme/pay" baseSha "aaa" headSha "bbb" }
    }
  }
}
```

**IR:** `before.side=BASE`, `after.side=HEAD` (walidacja T06).

### ex-05 — implements i traces_to

```cgl
cgl 1
change ch-impl {
  behavior b1 { title "Refund partial failure handling" }
  implementation impl1 {
    title "PaymentService.refund"
    summary "Maps processor errors to retryable flag."
  }
  impl1 implements b1
  impl1 traces_to b1
}
```

### ex-06 — evidence verifies

```cgl
cgl 1
change ch-ev {
  behavior b1 { title "Concurrent capture requests" }
  evidence ev1 {
    kind test
    outcome PASSED
    executionId "run-2026-10-08T10:00:00Z"
    sourceRefs {
      path "build/reports/tests/test/index.html"
      side HEAD
      contentHash "sha256:report…"
      snapshot { repoId "acme/pay" baseSha "aaa" headSha "bbb" }
    }
  }
  ev1 verifies b1
}
```

### ex-07 — invariant constrains

```cgl
cgl 1
change ch-inv {
  behavior b1 { title "Unique merchant reference" }
  invariant inv1 {
    title "merchant_ref unique per tenant"
    summary "DB unique constraint on (tenant_id, merchant_ref)."
  }
  inv1 constrains b1
}
```

### ex-08 — architecture, data, contract, integration, runtime

```cgl
cgl 1
change ch-layers {
  architecture a1 { title "Hexagonal ports" }
  data d1 { title "payments table" }
  contract k1 { title "REST POST /v1/payments" }
  integration mq1 { title "Kafka payment.events" }
  runtime rt1 : concurrency {
    title "Worker pool"
    summary "Bounded queue for capture jobs."
  }
  a1 affects d1
  k1 publishes mq1
  rt1 affects k1
}
```

### ex-09 — risk, question, decision

```cgl
cgl 1
change ch-rqd {
  risk r1 { title "Double capture under retry" summary "Idempotency key not propagated." }
  question q1 { title "Is processor idempotency sufficient?" }
  decision d1 {
    title "Accept with monitoring"
    summary "Ship with dashboard alert on duplicate capture rate."
  }
  r1 raises_question q1
  d1 supports q1
}
```

### ex-10 — pełny assess (six dimensions)

```cgl
cgl 1
change ch-assess {
  title "Assessment block"
  assess {
    behavior affected
    architecture affected
    data affected
    contracts unaffected
    integrations unknown
    runtime not_analyzed
  }
}
```

**IR:** sześć wpisów `review.Assessment` — zgodność z `RequiredAssessmentDimensions()`.

### ex-11 — review requirements

```cgl
cgl 1
change ch-req {
  behavior b1 { title "Public API change" }
  review api-policy-v1 {
    require human_review
    require compatibility_check
    depth standard
    actual human_review missing
    actual compatibility_check partial
  }
}
```

### ex-12 — canonical payment (T09 / QA scenariusz płatności)

Zintegrowany dokument: idempotency, partial refund failure, concurrent capture, unique constraint, test evidence ze snapshotem.

```cgl
cgl 1
change pay-change {
  metadata {
    graphId "g-payment-canonical"
    schemaVersion "1.0"
    policyVersion "payments-v1"
    completeness "partial"
  }
  intent pay-intent {
    title "Safe retries for payment capture"
    summary "Retry storms must not double-charge; partial refunds surface clearly."
  }
  behavior capture {
    title "Capture payment"
    summary "Idempotent capture; handles concurrent client retries."
    flow [ "validate idempotency key" "call processor capture" "persist status" ]
  }
  behavior refund-partial {
    title "Partial refund failure"
    summary "Processor may accept partial amount; errors mapped to user-visible state."
  }
  invariant uniq-merchant-ref {
    title "Unique (tenant_id, merchant_ref)"
    summary "Violations raise data integrity error before capture."
  }
  implementation pay-svc {
    title "PaymentService"
    summary "Spring service orchestrating capture/refund."
  }
  evidence test-concurrent {
    kind test
    outcome PASSED
    executionId "ci-job-8842"
    sourceRefs {
      path "src/test/java/PaymentConcurrencyTest.java"
      side HEAD
      startLine 1
      endLine 120
      contentHash "sha256:concurrent-test…"
      snapshot { repoId "acme/payments" baseSha "1111aaaa" headSha "2222bbbb" }
    }
  }
  evidence test-wrong-snap {
    kind test
    outcome STALE
    executionId "ci-job-7700"
  }
  risk double-capture { title "Double capture on retry" }
  assess {
    behavior affected
    architecture unaffected
    data affected
    contracts affected
    integrations affected
    runtime affected
  }
  review payments-v1 {
    require human_review
    require test_run
    depth deep
    actual test_run satisfied
  }
  pay-intent motivates pay-change
  capture depends_on uniq-merchant-ref
  pay-svc implements capture
  pay-svc implements refund-partial
  test-concurrent verifies capture
  uniq-merchant-ref constrains capture
  double-capture contradicts capture
  pay-svc traces_to capture
}
```

**IR (oczekiwane przez T09):** węzły wszystkich użytych typów; krawędzie `motivates`, `depends_on`, `implements`, `verifies`, `constrains`, `contradicts`, `traces_to`; assessments kompletne; requirements z polityki `payments-v1`; evidence z `PASSED` tylko gdy `executionId` obecne; `STALE` na wrong-snapshot case.

---

## Unicode i escape (przykład ex-unicode)

```cgl
cgl 1
change ch-unicode {
  behavior b1 {
    title "User-visible message"
    summary "Line1\nLine2 \"quoted\" \u{20AC} end"
  }
}
```

Po kompilacji pola `title`/`summary` w IR zawierają rzeczywiste znaki nowej linii, cudzysłów i euro — bez utraty (QA-C11 / T10).

---

## Głębokość zagnieżdżenia

Maksymalna głębokość zagnieżdżonych bloków `{ property* }` w v1: **32** poziomy. Przekroczenie → błąd z lokalizacją (`depth_limit_exceeded`, T09).

---

## Eksport T08

| Artifact | Lokalizacja |
| --- | --- |
| `T08:contract` | `docs/cgl/grammar.md` (ten dokument) |
| `T08:fixture` | przykład `ex-12-payment` (sekcja powyżej) |
| `T08:evidence` | `evals/evidence/T08/` — raport kwalifikacji Q08 |

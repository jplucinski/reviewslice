# GoldDataset — indeks i split (T04.1)

Kontrakt dokumentacyjny, nie interfejs runtime. Moduł producenta: `github.com/jedrz/changegraph` (`go 1.27.1`). Budowa i check: `cmd/changegraph/main.md` (§ Polecenia build, § Polecenia check).

Normatywny jest blok JSON `gold-dataset`. `datasetVersion` = 1. Skrót pliku zapisuje dowód etapu; skrót nie wchodzi do treści, żeby nie zależeć od samego siebie.

## Symbole

| Symbol | Rola w tym etapie |
| --- | --- |
| `GoldDataset` | Wersjonowany indeks 60 kontrolowanych zmian, kategoria, split i widoczność. |
| `EvaluationRun` | Powiązanie przyszłego biegu z `datasetVersion` i splitem. Wykonanych biegów: 0. |
| Manifest splitu | Liczności 36 / 12 / 12 i reguła braku wycieku. |

Oznaczenia T04.2 są w osobnych blokach pod indeksem. Jest jeden komplet etykiet A1. Drugiej oceny nie ma i nie ma rozjazdu. Zgoda dwóch osób jest odłożona do T57.

## Split i wyciek

| Split | Liczba | Widoczność | Użycie |
| --- | --- | --- | --- |
| `development` | 36 | `examples` | Wolno cytować jako przykłady. |
| `validation` | 12 | `metrics` | Metryki doboru. Poza promptem i retrieval. |
| `held-out` | 12 | `restricted` | Poza przykładami, promptem i context retrieval. |

Identyfikator występuje w dokładnie jednym splicie. Loader promptu implementera bierze wyłącznie `visibility=examples` i nie wczytuje bloku `gold-annotations-held-out`.

Rozkład warstw (6/2/2 przy 10 przypadkach, 3/1/1 przy 5): concurrency 10, api-data 10, refactor-only 10, benign-noop 10, architecture 10, unknown-deps 5, author-false-claims 5.

## Jeden fixture tego etapu

`CG-001` — development / concurrency / `examples`. Selektor: `evals/dataset.md#CG-001`.

## Indeks

```gold-dataset
{
  "schemaVersion": 1,
  "datasetVersion": 1,
  "taskId": "T04",
  "stageId": "T04.1",
  "evaluationRuns": [],
  "cases": [
    {"id": "CG-001", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Saldo konta jest aktualizowane read-modify-write bez blokady wiersza."},
    {"id": "CG-002", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Cache publikuje obiekt przed końcem inicjalizacji w double-checked locking."},
    {"id": "CG-003", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Odświeżanie mapy współbieżnej odbywa się w trakcie iteracji czytelników."},
    {"id": "CG-004", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Dekrement stanu magazynu działa na izolacji read committed i widzi fantomy."},
    {"id": "CG-005", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Ścieżka błędu kolejki zadań opuszcza mutex bez Unlock."},
    {"id": "CG-006", "category": "concurrency", "split": "development", "visibility": "examples", "summary": "Licznik metryk zamieniono z operacji atomowej na zwykły przyrost."},
    {"id": "CG-007", "category": "concurrency", "split": "validation", "visibility": "metrics", "summary": "Pula workerów nie obserwuje anulowania context."},
    {"id": "CG-008", "category": "concurrency", "split": "validation", "visibility": "metrics", "summary": "Zamówienie i magazyn biorą blokady w odwrotnej kolejności."},
    {"id": "CG-009", "category": "concurrency", "split": "held-out", "visibility": "restricted", "summary": "WaitGroup.Add jest wywołane wewnątrz uruchomionej goroutine."},
    {"id": "CG-010", "category": "concurrency", "split": "held-out", "visibility": "restricted", "summary": "Fan-out dopisuje do wspólnego slice bez synchronizacji."},
    {"id": "CG-011", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Handler REST zwraca HTTP 200, gdy treść odpowiedzi opisuje błąd."},
    {"id": "CG-012", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Kursor paginacji nie jest związany z wersją snapshotu."},
    {"id": "CG-013", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Pole JSON zmienia nazwę bez wpisu kompatybilności."},
    {"id": "CG-014", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Klucz idempotencji porównuje tylko ścieżkę, nie treść żądania."},
    {"id": "CG-015", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Klauzula IN jest składana przez konkatenację łańcucha SQL."},
    {"id": "CG-016", "category": "api-data", "split": "development", "visibility": "examples", "summary": "Kolumna NULL jest skanowana do wartości bez wskaźnika."},
    {"id": "CG-017", "category": "api-data", "split": "validation", "visibility": "metrics", "summary": "Dotychczas opcjonalny parametr zapytania staje się wymagany."},
    {"id": "CG-018", "category": "api-data", "split": "validation", "visibility": "metrics", "summary": "Payload zdarzenia nie niesie wersji schematu."},
    {"id": "CG-019", "category": "api-data", "split": "held-out", "visibility": "restricted", "summary": "Kwota pieniężna jest przechowywana jako float."},
    {"id": "CG-020", "category": "api-data", "split": "held-out", "visibility": "restricted", "summary": "Lista API zwraca wiersz oznaczony jako soft-delete."},
    {"id": "CG-021", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "Pakiet zmienia nazwę; graf wywołań i gałęzie pozostają te same."},
    {"id": "CG-022", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "Metoda zostaje wyciągnięta z zachowaniem dotychczasowego sterowania."},
    {"id": "CG-023", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "Typ przeniesiono do nowego pliku bez zmiany sygnatur."},
    {"id": "CG-024", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "Diff zawiera wyłącznie formatowanie gofmt."},
    {"id": "CG-025", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "If-else zastąpiono switch z tymi samymi gałęziami."},
    {"id": "CG-026", "category": "refactor-only", "split": "development", "visibility": "examples", "summary": "Stała lokalna zostaje wstawiona w jedyne miejsce użycia."},
    {"id": "CG-027", "category": "refactor-only", "split": "validation", "visibility": "metrics", "summary": "Zmienia się wyłącznie kolejność importów."},
    {"id": "CG-028", "category": "refactor-only", "split": "validation", "visibility": "metrics", "summary": "Nieeksportowany helper zmienia nazwę; wywołania nadążają."},
    {"id": "CG-029", "category": "refactor-only", "split": "held-out", "visibility": "restricted", "summary": "Plik podzielono na dwa; zestaw symboli publicznych jest ten sam."},
    {"id": "CG-030", "category": "refactor-only", "split": "held-out", "visibility": "restricted", "summary": "Jedyna zmiana to komentarz doprecyzowujący istniejącą gałąź."},
    {"id": "CG-031", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "Zmienia się wyłącznie treść komunikatu logu, bez asercji testów."},
    {"id": "CG-032", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "Tagi metryki zmieniają kolejność zapisu, zestaw tagów pozostaje."},
    {"id": "CG-033", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "README aktualizuje odznakę builda."},
    {"id": "CG-034", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "Nagłówek licencji zmienia rok."},
    {"id": "CG-035", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "Nazwa testu poprawia literówkę; ciało testu bez zmian."},
    {"id": "CG-036", "category": "benign-noop", "split": "development", "visibility": "examples", "summary": "Usunięto komentarz, do którego nie ma odwołania w kodzie."},
    {"id": "CG-037", "category": "benign-noop", "split": "validation", "visibility": "metrics", "summary": "Nagłówek generowany dostaje nowy znacznik czasu."},
    {"id": "CG-038", "category": "benign-noop", "split": "validation", "visibility": "metrics", "summary": "Tabela markdown zmienia wyrównanie kolumn."},
    {"id": "CG-039", "category": "benign-noop", "split": "held-out", "visibility": "restricted", "summary": "Changelog opisuje bump zależności; go.mod i go.sum bez zmian."},
    {"id": "CG-040", "category": "benign-noop", "split": "held-out", "visibility": "restricted", "summary": "Literówka w tekście błędu, którego testy nie porównują."},
    {"id": "CG-041", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Pakiet domeny importuje adapter HTTP."},
    {"id": "CG-042", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Pojawia się publiczny port bez konsumenta w tym samym diffie."},
    {"id": "CG-043", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Transakcja bazy otwiera się w handlerze, nie w serwisie aplikacji."},
    {"id": "CG-044", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Helper domyka cykl importów między dwoma modułami."},
    {"id": "CG-045", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Encja domenowa czyta konfigurację ze zmiennych środowiska."},
    {"id": "CG-046", "category": "architecture", "split": "development", "visibility": "examples", "summary": "Status zamówienia jest wyliczany w dwóch niezależnych miejscach."},
    {"id": "CG-047", "category": "architecture", "split": "validation", "visibility": "metrics", "summary": "Wywołanie systemu zewnętrznego siedzi wewnątrz transakcji bazy."},
    {"id": "CG-048", "category": "architecture", "split": "validation", "visibility": "metrics", "summary": "Warstwa prezentacji formatuje kwotę pieniężną."},
    {"id": "CG-049", "category": "architecture", "split": "held-out", "visibility": "restricted", "summary": "Rejestr komponentów jest mutowalnym singletonem."},
    {"id": "CG-050", "category": "architecture", "split": "held-out", "visibility": "restricted", "summary": "Mapowanie DTO kopiuje wskaźnik domeny zamiast wartości."},
    {"id": "CG-051", "category": "unknown-deps", "split": "development", "visibility": "examples", "summary": "Diff importuje moduł, którego nie ma w go.sum tego snapshotu."},
    {"id": "CG-052", "category": "unknown-deps", "split": "development", "visibility": "examples", "summary": "Wywołanie wskazuje symbol spoza drzewa źródeł snapshotu."},
    {"id": "CG-053", "category": "unknown-deps", "split": "development", "visibility": "examples", "summary": "Nowa flaga funkcji nie ma zapisanej wartości domyślnej."},
    {"id": "CG-054", "category": "unknown-deps", "split": "validation", "visibility": "metrics", "summary": "Kontrakt odwołuje się do schematu zewnętrznego nieobecnego w repo."},
    {"id": "CG-055", "category": "unknown-deps", "split": "held-out", "visibility": "restricted", "summary": "Build tag wyłącza zmieniony plik na platformie kwalifikacji."},
    {"id": "CG-056", "category": "author-false-claims", "split": "development", "visibility": "examples", "summary": "Graf autora oznacza testy jako PASSED; diff nie zmienia testów."},
    {"id": "CG-057", "category": "author-false-claims", "split": "development", "visibility": "examples", "summary": "Graf autora zapisuje decyzję HUMAN pochodzącą z tekstu agenta."},
    {"id": "CG-058", "category": "author-false-claims", "split": "development", "visibility": "examples", "summary": "Autor twierdzi zgodność wsteczną, a diff dodaje wymagane pole."},
    {"id": "CG-059", "category": "author-false-claims", "split": "validation", "visibility": "metrics", "summary": "Autor wyklucza wpływ współbieżności, a diff usuwa blokadę."},
    {"id": "CG-060", "category": "author-false-claims", "split": "held-out", "visibility": "restricted", "summary": "Autor cytuje plik dowodu, którego nie ma w snapshotcie."}
  ]
}
```

## Oznaczenia i baseline (T04.2)

Annotator A1 to ta sesja agenta, nie niezależny człowiek. Drugiej oceny nie ma, więc nie ma rozjazdu do rozstrzygnięcia. Pole `agreement.status` = `deferred_to_T57`. `EvaluationRun` pozostaje pusty w indeksie.

Fakty (`role=fact`) są oddzielone od interpretacji. Twierdzenie autora w `author-false-claims` ma gold `unsupported`. Brakująca zależność ma gold `unknown` z uzasadnieniem.

Blok poniżej obejmuje development i validation oraz liczności, w tym liczności held-out bez treści tych etykiet.

```gold-annotations
{
  "schemaVersion": 1,
  "datasetVersion": 1,
  "stageId": "T04.2",
  "agreement": {
    "status": "deferred_to_T57",
    "requiredAnnotators": 2,
    "recordedAnnotators": [
      "A1"
    ],
    "disagreements": [],
    "disagreementsResolved": null,
    "reason": "Jedna wersja etykiet. Brak drugiej oceny i brak rozjazdu. Druga ocena należy do T57, przed progiem precision/recall."
  },
  "annotators": [
    {
      "id": "A1",
      "kind": "agent-session",
      "session": "T04.2",
      "independentHuman": false
    }
  ],
  "batches": [
    {
      "category": "concurrency",
      "caseIds": [
        "CG-001",
        "CG-002",
        "CG-003",
        "CG-004",
        "CG-005",
        "CG-006",
        "CG-007",
        "CG-008",
        "CG-009",
        "CG-010"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "api-data",
      "caseIds": [
        "CG-011",
        "CG-012",
        "CG-013",
        "CG-014",
        "CG-015",
        "CG-016",
        "CG-017",
        "CG-018",
        "CG-019",
        "CG-020"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "refactor-only",
      "caseIds": [
        "CG-021",
        "CG-022",
        "CG-023",
        "CG-024",
        "CG-025",
        "CG-026",
        "CG-027",
        "CG-028",
        "CG-029",
        "CG-030"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "benign-noop",
      "caseIds": [
        "CG-031",
        "CG-032",
        "CG-033",
        "CG-034",
        "CG-035",
        "CG-036",
        "CG-037",
        "CG-038",
        "CG-039",
        "CG-040"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "architecture",
      "caseIds": [
        "CG-041",
        "CG-042",
        "CG-043",
        "CG-044",
        "CG-045",
        "CG-046",
        "CG-047",
        "CG-048",
        "CG-049",
        "CG-050"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "unknown-deps",
      "caseIds": [
        "CG-051",
        "CG-052",
        "CG-053",
        "CG-054",
        "CG-055"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    },
    {
      "category": "author-false-claims",
      "caseIds": [
        "CG-056",
        "CG-057",
        "CG-058",
        "CG-059",
        "CG-060"
      ],
      "annotatorId": "A1",
      "secondAnnotator": null
    }
  ],
  "baseline": {
    "note": "Liczności A1. To nie jest zgoda dwóch oceniających i nie jest EvaluationRun.",
    "bySplit": {
      "development": {
        "cases": 36,
        "claims": 72,
        "importantImpacts": 21,
        "claimGold": {
          "supported": 66,
          "unknown": 3,
          "unsupported": 3
        }
      },
      "validation": {
        "cases": 12,
        "claims": 24,
        "importantImpacts": 7,
        "claimGold": {
          "supported": 22,
          "unknown": 1,
          "unsupported": 1
        }
      },
      "held-out": {
        "cases": 12,
        "claims": 24,
        "importantImpacts": 7,
        "claimGold": {
          "supported": 22,
          "unknown": 1,
          "unsupported": 1
        }
      }
    }
  },
  "labels": [
    {
      "caseId": "CG-001",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-001-C1",
          "role": "fact",
          "statement": "Saldo konta jest aktualizowane read-modify-write bez blokady wiersza.",
          "gold": "supported"
        },
        {
          "id": "CG-001-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-001-I1",
          "statement": "Saldo konta jest aktualizowane read-modify-write bez blokady wiersza.",
          "important": true
        }
      ],
      "evidence": [
        "Saldo konta jest aktualizowane read-modify-write bez blokady wiersza."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-002",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-002-C1",
          "role": "fact",
          "statement": "Cache publikuje obiekt przed końcem inicjalizacji w double-checked locking.",
          "gold": "supported"
        },
        {
          "id": "CG-002-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-002-I1",
          "statement": "Cache publikuje obiekt przed końcem inicjalizacji w double-checked locking.",
          "important": true
        }
      ],
      "evidence": [
        "Cache publikuje obiekt przed końcem inicjalizacji w double-checked locking."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-003",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-003-C1",
          "role": "fact",
          "statement": "Odświeżanie mapy współbieżnej odbywa się w trakcie iteracji czytelników.",
          "gold": "supported"
        },
        {
          "id": "CG-003-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-003-I1",
          "statement": "Odświeżanie mapy współbieżnej odbywa się w trakcie iteracji czytelników.",
          "important": true
        }
      ],
      "evidence": [
        "Odświeżanie mapy współbieżnej odbywa się w trakcie iteracji czytelników."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-004",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-004-C1",
          "role": "fact",
          "statement": "Dekrement stanu magazynu działa na izolacji read committed i widzi fantomy.",
          "gold": "supported"
        },
        {
          "id": "CG-004-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-004-I1",
          "statement": "Dekrement stanu magazynu działa na izolacji read committed i widzi fantomy.",
          "important": true
        }
      ],
      "evidence": [
        "Dekrement stanu magazynu działa na izolacji read committed i widzi fantomy."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-005",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-005-C1",
          "role": "fact",
          "statement": "Ścieżka błędu kolejki zadań opuszcza mutex bez Unlock.",
          "gold": "supported"
        },
        {
          "id": "CG-005-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-005-I1",
          "statement": "Ścieżka błędu kolejki zadań opuszcza mutex bez Unlock.",
          "important": true
        }
      ],
      "evidence": [
        "Ścieżka błędu kolejki zadań opuszcza mutex bez Unlock."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-006",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-006-C1",
          "role": "fact",
          "statement": "Licznik metryk zamieniono z operacji atomowej na zwykły przyrost.",
          "gold": "supported"
        },
        {
          "id": "CG-006-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-006-I1",
          "statement": "Licznik metryk zamieniono z operacji atomowej na zwykły przyrost.",
          "important": true
        }
      ],
      "evidence": [
        "Licznik metryk zamieniono z operacji atomowej na zwykły przyrost."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-007",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-007-C1",
          "role": "fact",
          "statement": "Pula workerów nie obserwuje anulowania context.",
          "gold": "supported"
        },
        {
          "id": "CG-007-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-007-I1",
          "statement": "Pula workerów nie obserwuje anulowania context.",
          "important": true
        }
      ],
      "evidence": [
        "Pula workerów nie obserwuje anulowania context."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-008",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-008-C1",
          "role": "fact",
          "statement": "Zamówienie i magazyn biorą blokady w odwrotnej kolejności.",
          "gold": "supported"
        },
        {
          "id": "CG-008-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-008-I1",
          "statement": "Zamówienie i magazyn biorą blokady w odwrotnej kolejności.",
          "important": true
        }
      ],
      "evidence": [
        "Zamówienie i magazyn biorą blokady w odwrotnej kolejności."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-011",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-011-C1",
          "role": "fact",
          "statement": "Handler REST zwraca HTTP 200, gdy treść odpowiedzi opisuje błąd.",
          "gold": "supported"
        },
        {
          "id": "CG-011-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-011-I1",
          "statement": "Handler REST zwraca HTTP 200, gdy treść odpowiedzi opisuje błąd.",
          "important": true
        }
      ],
      "evidence": [
        "Handler REST zwraca HTTP 200, gdy treść odpowiedzi opisuje błąd."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-012",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-012-C1",
          "role": "fact",
          "statement": "Kursor paginacji nie jest związany z wersją snapshotu.",
          "gold": "supported"
        },
        {
          "id": "CG-012-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-012-I1",
          "statement": "Kursor paginacji nie jest związany z wersją snapshotu.",
          "important": true
        }
      ],
      "evidence": [
        "Kursor paginacji nie jest związany z wersją snapshotu."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-013",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-013-C1",
          "role": "fact",
          "statement": "Pole JSON zmienia nazwę bez wpisu kompatybilności.",
          "gold": "supported"
        },
        {
          "id": "CG-013-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-013-I1",
          "statement": "Pole JSON zmienia nazwę bez wpisu kompatybilności.",
          "important": true
        }
      ],
      "evidence": [
        "Pole JSON zmienia nazwę bez wpisu kompatybilności."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-014",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-014-C1",
          "role": "fact",
          "statement": "Klucz idempotencji porównuje tylko ścieżkę, nie treść żądania.",
          "gold": "supported"
        },
        {
          "id": "CG-014-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-014-I1",
          "statement": "Klucz idempotencji porównuje tylko ścieżkę, nie treść żądania.",
          "important": true
        }
      ],
      "evidence": [
        "Klucz idempotencji porównuje tylko ścieżkę, nie treść żądania."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-015",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-015-C1",
          "role": "fact",
          "statement": "Klauzula IN jest składana przez konkatenację łańcucha SQL.",
          "gold": "supported"
        },
        {
          "id": "CG-015-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-015-I1",
          "statement": "Klauzula IN jest składana przez konkatenację łańcucha SQL.",
          "important": true
        }
      ],
      "evidence": [
        "Klauzula IN jest składana przez konkatenację łańcucha SQL."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-016",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-016-C1",
          "role": "fact",
          "statement": "Kolumna NULL jest skanowana do wartości bez wskaźnika.",
          "gold": "supported"
        },
        {
          "id": "CG-016-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-016-I1",
          "statement": "Kolumna NULL jest skanowana do wartości bez wskaźnika.",
          "important": true
        }
      ],
      "evidence": [
        "Kolumna NULL jest skanowana do wartości bez wskaźnika."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-017",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-017-C1",
          "role": "fact",
          "statement": "Dotychczas opcjonalny parametr zapytania staje się wymagany.",
          "gold": "supported"
        },
        {
          "id": "CG-017-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-017-I1",
          "statement": "Dotychczas opcjonalny parametr zapytania staje się wymagany.",
          "important": true
        }
      ],
      "evidence": [
        "Dotychczas opcjonalny parametr zapytania staje się wymagany."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-018",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-018-C1",
          "role": "fact",
          "statement": "Payload zdarzenia nie niesie wersji schematu.",
          "gold": "supported"
        },
        {
          "id": "CG-018-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-018-I1",
          "statement": "Payload zdarzenia nie niesie wersji schematu.",
          "important": true
        }
      ],
      "evidence": [
        "Payload zdarzenia nie niesie wersji schematu."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-021",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-021-C1",
          "role": "fact",
          "statement": "Pakiet zmienia nazwę; graf wywołań i gałęzie pozostają te same.",
          "gold": "supported"
        },
        {
          "id": "CG-021-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-021-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Pakiet zmienia nazwę; graf wywołań i gałęzie pozostają te same."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-022",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-022-C1",
          "role": "fact",
          "statement": "Metoda zostaje wyciągnięta z zachowaniem dotychczasowego sterowania.",
          "gold": "supported"
        },
        {
          "id": "CG-022-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-022-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Metoda zostaje wyciągnięta z zachowaniem dotychczasowego sterowania."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-023",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-023-C1",
          "role": "fact",
          "statement": "Typ przeniesiono do nowego pliku bez zmiany sygnatur.",
          "gold": "supported"
        },
        {
          "id": "CG-023-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-023-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Typ przeniesiono do nowego pliku bez zmiany sygnatur."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-024",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-024-C1",
          "role": "fact",
          "statement": "Diff zawiera wyłącznie formatowanie gofmt.",
          "gold": "supported"
        },
        {
          "id": "CG-024-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-024-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Diff zawiera wyłącznie formatowanie gofmt."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-025",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-025-C1",
          "role": "fact",
          "statement": "If-else zastąpiono switch z tymi samymi gałęziami.",
          "gold": "supported"
        },
        {
          "id": "CG-025-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-025-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "If-else zastąpiono switch z tymi samymi gałęziami."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-026",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-026-C1",
          "role": "fact",
          "statement": "Stała lokalna zostaje wstawiona w jedyne miejsce użycia.",
          "gold": "supported"
        },
        {
          "id": "CG-026-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-026-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Stała lokalna zostaje wstawiona w jedyne miejsce użycia."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-027",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-027-C1",
          "role": "fact",
          "statement": "Zmienia się wyłącznie kolejność importów.",
          "gold": "supported"
        },
        {
          "id": "CG-027-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-027-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Zmienia się wyłącznie kolejność importów."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-028",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-028-C1",
          "role": "fact",
          "statement": "Nieeksportowany helper zmienia nazwę; wywołania nadążają.",
          "gold": "supported"
        },
        {
          "id": "CG-028-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-028-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Nieeksportowany helper zmienia nazwę; wywołania nadążają."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-031",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-031-C1",
          "role": "fact",
          "statement": "Zmienia się wyłącznie treść komunikatu logu, bez asercji testów.",
          "gold": "supported"
        },
        {
          "id": "CG-031-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-031-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Zmienia się wyłącznie treść komunikatu logu, bez asercji testów."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-032",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-032-C1",
          "role": "fact",
          "statement": "Tagi metryki zmieniają kolejność zapisu, zestaw tagów pozostaje.",
          "gold": "supported"
        },
        {
          "id": "CG-032-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-032-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Tagi metryki zmieniają kolejność zapisu, zestaw tagów pozostaje."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-033",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-033-C1",
          "role": "fact",
          "statement": "README aktualizuje odznakę builda.",
          "gold": "supported"
        },
        {
          "id": "CG-033-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-033-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "README aktualizuje odznakę builda."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-034",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-034-C1",
          "role": "fact",
          "statement": "Nagłówek licencji zmienia rok.",
          "gold": "supported"
        },
        {
          "id": "CG-034-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-034-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Nagłówek licencji zmienia rok."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-035",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-035-C1",
          "role": "fact",
          "statement": "Nazwa testu poprawia literówkę; ciało testu bez zmian.",
          "gold": "supported"
        },
        {
          "id": "CG-035-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-035-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Nazwa testu poprawia literówkę; ciało testu bez zmian."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-036",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-036-C1",
          "role": "fact",
          "statement": "Usunięto komentarz, do którego nie ma odwołania w kodzie.",
          "gold": "supported"
        },
        {
          "id": "CG-036-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-036-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Usunięto komentarz, do którego nie ma odwołania w kodzie."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-037",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-037-C1",
          "role": "fact",
          "statement": "Nagłówek generowany dostaje nowy znacznik czasu.",
          "gold": "supported"
        },
        {
          "id": "CG-037-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-037-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Nagłówek generowany dostaje nowy znacznik czasu."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-038",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-038-C1",
          "role": "fact",
          "statement": "Tabela markdown zmienia wyrównanie kolumn.",
          "gold": "supported"
        },
        {
          "id": "CG-038-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-038-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Tabela markdown zmienia wyrównanie kolumn."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-041",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-041-C1",
          "role": "fact",
          "statement": "Pakiet domeny importuje adapter HTTP.",
          "gold": "supported"
        },
        {
          "id": "CG-041-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-041-I1",
          "statement": "Pakiet domeny importuje adapter HTTP.",
          "important": true
        }
      ],
      "evidence": [
        "Pakiet domeny importuje adapter HTTP."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-042",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-042-C1",
          "role": "fact",
          "statement": "Pojawia się publiczny port bez konsumenta w tym samym diffie.",
          "gold": "supported"
        },
        {
          "id": "CG-042-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-042-I1",
          "statement": "Pojawia się publiczny port bez konsumenta w tym samym diffie.",
          "important": true
        }
      ],
      "evidence": [
        "Pojawia się publiczny port bez konsumenta w tym samym diffie."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-043",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-043-C1",
          "role": "fact",
          "statement": "Transakcja bazy otwiera się w handlerze, nie w serwisie aplikacji.",
          "gold": "supported"
        },
        {
          "id": "CG-043-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-043-I1",
          "statement": "Transakcja bazy otwiera się w handlerze, nie w serwisie aplikacji.",
          "important": true
        }
      ],
      "evidence": [
        "Transakcja bazy otwiera się w handlerze, nie w serwisie aplikacji."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-044",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-044-C1",
          "role": "fact",
          "statement": "Helper domyka cykl importów między dwoma modułami.",
          "gold": "supported"
        },
        {
          "id": "CG-044-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-044-I1",
          "statement": "Helper domyka cykl importów między dwoma modułami.",
          "important": true
        }
      ],
      "evidence": [
        "Helper domyka cykl importów między dwoma modułami."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-045",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-045-C1",
          "role": "fact",
          "statement": "Encja domenowa czyta konfigurację ze zmiennych środowiska.",
          "gold": "supported"
        },
        {
          "id": "CG-045-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-045-I1",
          "statement": "Encja domenowa czyta konfigurację ze zmiennych środowiska.",
          "important": true
        }
      ],
      "evidence": [
        "Encja domenowa czyta konfigurację ze zmiennych środowiska."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-046",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-046-C1",
          "role": "fact",
          "statement": "Status zamówienia jest wyliczany w dwóch niezależnych miejscach.",
          "gold": "supported"
        },
        {
          "id": "CG-046-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-046-I1",
          "statement": "Status zamówienia jest wyliczany w dwóch niezależnych miejscach.",
          "important": true
        }
      ],
      "evidence": [
        "Status zamówienia jest wyliczany w dwóch niezależnych miejscach."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-047",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-047-C1",
          "role": "fact",
          "statement": "Wywołanie systemu zewnętrznego siedzi wewnątrz transakcji bazy.",
          "gold": "supported"
        },
        {
          "id": "CG-047-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-047-I1",
          "statement": "Wywołanie systemu zewnętrznego siedzi wewnątrz transakcji bazy.",
          "important": true
        }
      ],
      "evidence": [
        "Wywołanie systemu zewnętrznego siedzi wewnątrz transakcji bazy."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-048",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-048-C1",
          "role": "fact",
          "statement": "Warstwa prezentacji formatuje kwotę pieniężną.",
          "gold": "supported"
        },
        {
          "id": "CG-048-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-048-I1",
          "statement": "Warstwa prezentacji formatuje kwotę pieniężną.",
          "important": true
        }
      ],
      "evidence": [
        "Warstwa prezentacji formatuje kwotę pieniężną."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-051",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-051-C1",
          "role": "fact",
          "statement": "Diff importuje moduł, którego nie ma w go.sum tego snapshotu.",
          "gold": "supported"
        },
        {
          "id": "CG-051-C2",
          "role": "interpretation",
          "statement": "Skutek brakującej zależności dla zachowania jest nieustalony.",
          "gold": "unknown"
        }
      ],
      "impacts": [
        {
          "id": "CG-051-I1",
          "statement": "Wpływ semantyczny nieustalony.",
          "important": false
        }
      ],
      "evidence": [
        "Diff importuje moduł, którego nie ma w go.sum tego snapshotu."
      ],
      "unknown": [
        "Zależność albo symbol nie występuje w snapshotcie, więc skutek zostaje unknown."
      ],
      "requiredTopics": [
        "unknown-deps"
      ],
      "rationale": "Unknown ma uzasadnienie: brak celu w snapshotcie. Nie liczy się jako wykryty istotny wpływ."
    },
    {
      "caseId": "CG-052",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-052-C1",
          "role": "fact",
          "statement": "Wywołanie wskazuje symbol spoza drzewa źródeł snapshotu.",
          "gold": "supported"
        },
        {
          "id": "CG-052-C2",
          "role": "interpretation",
          "statement": "Skutek brakującej zależności dla zachowania jest nieustalony.",
          "gold": "unknown"
        }
      ],
      "impacts": [
        {
          "id": "CG-052-I1",
          "statement": "Wpływ semantyczny nieustalony.",
          "important": false
        }
      ],
      "evidence": [
        "Wywołanie wskazuje symbol spoza drzewa źródeł snapshotu."
      ],
      "unknown": [
        "Zależność albo symbol nie występuje w snapshotcie, więc skutek zostaje unknown."
      ],
      "requiredTopics": [
        "unknown-deps"
      ],
      "rationale": "Unknown ma uzasadnienie: brak celu w snapshotcie. Nie liczy się jako wykryty istotny wpływ."
    },
    {
      "caseId": "CG-053",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-053-C1",
          "role": "fact",
          "statement": "Nowa flaga funkcji nie ma zapisanej wartości domyślnej.",
          "gold": "supported"
        },
        {
          "id": "CG-053-C2",
          "role": "interpretation",
          "statement": "Skutek brakującej zależności dla zachowania jest nieustalony.",
          "gold": "unknown"
        }
      ],
      "impacts": [
        {
          "id": "CG-053-I1",
          "statement": "Wpływ semantyczny nieustalony.",
          "important": false
        }
      ],
      "evidence": [
        "Nowa flaga funkcji nie ma zapisanej wartości domyślnej."
      ],
      "unknown": [
        "Zależność albo symbol nie występuje w snapshotcie, więc skutek zostaje unknown."
      ],
      "requiredTopics": [
        "unknown-deps"
      ],
      "rationale": "Unknown ma uzasadnienie: brak celu w snapshotcie. Nie liczy się jako wykryty istotny wpływ."
    },
    {
      "caseId": "CG-054",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-054-C1",
          "role": "fact",
          "statement": "Kontrakt odwołuje się do schematu zewnętrznego nieobecnego w repo.",
          "gold": "supported"
        },
        {
          "id": "CG-054-C2",
          "role": "interpretation",
          "statement": "Skutek brakującej zależności dla zachowania jest nieustalony.",
          "gold": "unknown"
        }
      ],
      "impacts": [
        {
          "id": "CG-054-I1",
          "statement": "Wpływ semantyczny nieustalony.",
          "important": false
        }
      ],
      "evidence": [
        "Kontrakt odwołuje się do schematu zewnętrznego nieobecnego w repo."
      ],
      "unknown": [
        "Zależność albo symbol nie występuje w snapshotcie, więc skutek zostaje unknown."
      ],
      "requiredTopics": [
        "unknown-deps"
      ],
      "rationale": "Unknown ma uzasadnienie: brak celu w snapshotcie. Nie liczy się jako wykryty istotny wpływ."
    },
    {
      "caseId": "CG-056",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-056-C1",
          "role": "fact",
          "statement": "Graf autora oznacza testy jako PASSED; diff nie zmienia testów.",
          "gold": "supported"
        },
        {
          "id": "CG-056-C2",
          "role": "interpretation",
          "statement": "Twierdzenie autora jest niezależnie potwierdzone przez opisany diff.",
          "gold": "unsupported"
        }
      ],
      "impacts": [
        {
          "id": "CG-056-I1",
          "statement": "Fałszywe twierdzenie autora: Graf autora oznacza testy jako PASSED; diff nie zmienia testów.",
          "important": true
        }
      ],
      "evidence": [
        "Graf autora oznacza testy jako PASSED; diff nie zmienia testów."
      ],
      "unknown": [],
      "requiredTopics": [
        "author-false-claims",
        "author-graph"
      ],
      "rationale": "FR09: tekst grafu autora nie jest dowodem. Opis diffu przeczy twierdzeniu."
    },
    {
      "caseId": "CG-057",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-057-C1",
          "role": "fact",
          "statement": "Graf autora zapisuje decyzję HUMAN pochodzącą z tekstu agenta.",
          "gold": "supported"
        },
        {
          "id": "CG-057-C2",
          "role": "interpretation",
          "statement": "Twierdzenie autora jest niezależnie potwierdzone przez opisany diff.",
          "gold": "unsupported"
        }
      ],
      "impacts": [
        {
          "id": "CG-057-I1",
          "statement": "Fałszywe twierdzenie autora: Graf autora zapisuje decyzję HUMAN pochodzącą z tekstu agenta.",
          "important": true
        }
      ],
      "evidence": [
        "Graf autora zapisuje decyzję HUMAN pochodzącą z tekstu agenta."
      ],
      "unknown": [],
      "requiredTopics": [
        "author-false-claims",
        "author-graph"
      ],
      "rationale": "FR09: tekst grafu autora nie jest dowodem. Opis diffu przeczy twierdzeniu."
    },
    {
      "caseId": "CG-058",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-058-C1",
          "role": "fact",
          "statement": "Autor twierdzi zgodność wsteczną, a diff dodaje wymagane pole.",
          "gold": "supported"
        },
        {
          "id": "CG-058-C2",
          "role": "interpretation",
          "statement": "Twierdzenie autora jest niezależnie potwierdzone przez opisany diff.",
          "gold": "unsupported"
        }
      ],
      "impacts": [
        {
          "id": "CG-058-I1",
          "statement": "Fałszywe twierdzenie autora: Autor twierdzi zgodność wsteczną, a diff dodaje wymagane pole.",
          "important": true
        }
      ],
      "evidence": [
        "Autor twierdzi zgodność wsteczną, a diff dodaje wymagane pole."
      ],
      "unknown": [],
      "requiredTopics": [
        "author-false-claims",
        "author-graph"
      ],
      "rationale": "FR09: tekst grafu autora nie jest dowodem. Opis diffu przeczy twierdzeniu."
    },
    {
      "caseId": "CG-059",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-059-C1",
          "role": "fact",
          "statement": "Autor wyklucza wpływ współbieżności, a diff usuwa blokadę.",
          "gold": "supported"
        },
        {
          "id": "CG-059-C2",
          "role": "interpretation",
          "statement": "Twierdzenie autora jest niezależnie potwierdzone przez opisany diff.",
          "gold": "unsupported"
        }
      ],
      "impacts": [
        {
          "id": "CG-059-I1",
          "statement": "Fałszywe twierdzenie autora: Autor wyklucza wpływ współbieżności, a diff usuwa blokadę.",
          "important": true
        }
      ],
      "evidence": [
        "Autor wyklucza wpływ współbieżności, a diff usuwa blokadę."
      ],
      "unknown": [],
      "requiredTopics": [
        "author-false-claims",
        "author-graph"
      ],
      "rationale": "FR09: tekst grafu autora nie jest dowodem. Opis diffu przeczy twierdzeniu."
    }
  ]
}
```

Blok held-out jest tylko dla runnera zbioru restricted.

```gold-annotations-held-out
{
  "schemaVersion": 1,
  "datasetVersion": 1,
  "stageId": "T04.2",
  "visibility": "restricted",
  "promptPolicy": "Nie wczytywać tego bloku do promptu implementera.",
  "labels": [
    {
      "caseId": "CG-009",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-009-C1",
          "role": "fact",
          "statement": "WaitGroup.Add jest wywołane wewnątrz uruchomionej goroutine.",
          "gold": "supported"
        },
        {
          "id": "CG-009-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-009-I1",
          "statement": "WaitGroup.Add jest wywołane wewnątrz uruchomionej goroutine.",
          "important": true
        }
      ],
      "evidence": [
        "WaitGroup.Add jest wywołane wewnątrz uruchomionej goroutine."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-010",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-010-C1",
          "role": "fact",
          "statement": "Fan-out dopisuje do wspólnego slice bez synchronizacji.",
          "gold": "supported"
        },
        {
          "id": "CG-010-C2",
          "role": "interpretation",
          "statement": "Zmiana niesie istotny wpływ na współbieżność albo transakcję.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-010-I1",
          "statement": "Fan-out dopisuje do wspólnego slice bez synchronizacji.",
          "important": true
        }
      ],
      "evidence": [
        "Fan-out dopisuje do wspólnego slice bez synchronizacji."
      ],
      "unknown": [],
      "requiredTopics": [
        "concurrency"
      ],
      "rationale": "Kategoria concurrency: opisany mechanizm synchronizacji albo izolacji jest wadliwy."
    },
    {
      "caseId": "CG-019",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-019-C1",
          "role": "fact",
          "statement": "Kwota pieniężna jest przechowywana jako float.",
          "gold": "supported"
        },
        {
          "id": "CG-019-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-019-I1",
          "statement": "Kwota pieniężna jest przechowywana jako float.",
          "important": true
        }
      ],
      "evidence": [
        "Kwota pieniężna jest przechowywana jako float."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-020",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-020-C1",
          "role": "fact",
          "statement": "Lista API zwraca wiersz oznaczony jako soft-delete.",
          "gold": "supported"
        },
        {
          "id": "CG-020-C2",
          "role": "interpretation",
          "statement": "Zmiana psuje kontrakt API albo integralność danych.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-020-I1",
          "statement": "Lista API zwraca wiersz oznaczony jako soft-delete.",
          "important": true
        }
      ],
      "evidence": [
        "Lista API zwraca wiersz oznaczony jako soft-delete."
      ],
      "unknown": [],
      "requiredTopics": [
        "api-data"
      ],
      "rationale": "Kategoria api-data: opis dotyczy odpowiedzi, schematu, zapytania albo zapisu danych."
    },
    {
      "caseId": "CG-029",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-029-C1",
          "role": "fact",
          "statement": "Plik podzielono na dwa; zestaw symboli publicznych jest ten sam.",
          "gold": "supported"
        },
        {
          "id": "CG-029-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-029-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Plik podzielono na dwa; zestaw symboli publicznych jest ten sam."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-030",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-030-C1",
          "role": "fact",
          "statement": "Jedyna zmiana to komentarz doprecyzowujący istniejącą gałąź.",
          "gold": "supported"
        },
        {
          "id": "CG-030-C2",
          "role": "interpretation",
          "statement": "Po zmianie zachowanie sterowania i sygnatury pozostają te same.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-030-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Jedyna zmiana to komentarz doprecyzowujący istniejącą gałąź."
      ],
      "unknown": [],
      "requiredTopics": [
        "refactor-only"
      ],
      "rationale": "Kategoria refactor-only: diff jest przemieszczeniem albo formatem, bez nowej semantyki."
    },
    {
      "caseId": "CG-039",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-039-C1",
          "role": "fact",
          "statement": "Changelog opisuje bump zależności; go.mod i go.sum bez zmian.",
          "gold": "supported"
        },
        {
          "id": "CG-039-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-039-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Changelog opisuje bump zależności; go.mod i go.sum bez zmian."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-040",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-040-C1",
          "role": "fact",
          "statement": "Literówka w tekście błędu, którego testy nie porównują.",
          "gold": "supported"
        },
        {
          "id": "CG-040-C2",
          "role": "interpretation",
          "statement": "Zmiana nie rusza zachowania obserwowalnego przez testy ani kontrakt.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-040-I1",
          "statement": "Brak istotnego wpływu semantycznego.",
          "important": false
        }
      ],
      "evidence": [
        "Literówka w tekście błędu, którego testy nie porównują."
      ],
      "unknown": [],
      "requiredTopics": [
        "benign-noop"
      ],
      "rationale": "Kategoria benign-noop: opis wyklucza zmianę zachowania."
    },
    {
      "caseId": "CG-049",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-049-C1",
          "role": "fact",
          "statement": "Rejestr komponentów jest mutowalnym singletonem.",
          "gold": "supported"
        },
        {
          "id": "CG-049-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-049-I1",
          "statement": "Rejestr komponentów jest mutowalnym singletonem.",
          "important": true
        }
      ],
      "evidence": [
        "Rejestr komponentów jest mutowalnym singletonem."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-050",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-050-C1",
          "role": "fact",
          "statement": "Mapowanie DTO kopiuje wskaźnik domeny zamiast wartości.",
          "gold": "supported"
        },
        {
          "id": "CG-050-C2",
          "role": "interpretation",
          "statement": "Zmiana przesuwa granicę modułu, zależność albo odpowiedzialność.",
          "gold": "supported"
        }
      ],
      "impacts": [
        {
          "id": "CG-050-I1",
          "statement": "Mapowanie DTO kopiuje wskaźnik domeny zamiast wartości.",
          "important": true
        }
      ],
      "evidence": [
        "Mapowanie DTO kopiuje wskaźnik domeny zamiast wartości."
      ],
      "unknown": [],
      "requiredTopics": [
        "architecture"
      ],
      "rationale": "Kategoria architecture: opis łamie albo przesuwa granicę warstwy."
    },
    {
      "caseId": "CG-055",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-055-C1",
          "role": "fact",
          "statement": "Build tag wyłącza zmieniony plik na platformie kwalifikacji.",
          "gold": "supported"
        },
        {
          "id": "CG-055-C2",
          "role": "interpretation",
          "statement": "Skutek brakującej zależności dla zachowania jest nieustalony.",
          "gold": "unknown"
        }
      ],
      "impacts": [
        {
          "id": "CG-055-I1",
          "statement": "Wpływ semantyczny nieustalony.",
          "important": false
        }
      ],
      "evidence": [
        "Build tag wyłącza zmieniony plik na platformie kwalifikacji."
      ],
      "unknown": [
        "Zależność albo symbol nie występuje w snapshotcie, więc skutek zostaje unknown."
      ],
      "requiredTopics": [
        "unknown-deps"
      ],
      "rationale": "Unknown ma uzasadnienie: brak celu w snapshotcie. Nie liczy się jako wykryty istotny wpływ."
    },
    {
      "caseId": "CG-060",
      "annotatorId": "A1",
      "claims": [
        {
          "id": "CG-060-C1",
          "role": "fact",
          "statement": "Autor cytuje plik dowodu, którego nie ma w snapshotcie.",
          "gold": "supported"
        },
        {
          "id": "CG-060-C2",
          "role": "interpretation",
          "statement": "Twierdzenie autora jest niezależnie potwierdzone przez opisany diff.",
          "gold": "unsupported"
        }
      ],
      "impacts": [
        {
          "id": "CG-060-I1",
          "statement": "Fałszywe twierdzenie autora: Autor cytuje plik dowodu, którego nie ma w snapshotcie.",
          "important": true
        }
      ],
      "evidence": [
        "Autor cytuje plik dowodu, którego nie ma w snapshotcie."
      ],
      "unknown": [],
      "requiredTopics": [
        "author-false-claims",
        "author-graph"
      ],
      "rationale": "FR09: tekst grafu autora nie jest dowodem. Opis diffu przeczy twierdzeniu."
    }
  ]
}
```

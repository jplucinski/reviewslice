# Change Graph

**Lokalne review zmian w repozytoriach Java/Spring — z grafem semantycznym, ekranem przed/po i trybem *review by exception*.**

Change Graph bierze dwie rewizje Gita, buduje z nich deterministyczny graf zmiany (intencja, inwarianty, zachowanie, ryzyka, pytania, dowody) i otwiera widok review w terminalu. Model (OpenRouter) może dopisać interpretację i opis zmiany; **decyzję i akceptację wyjątków zapisuje człowiek**.

> Graf nie jest dowodem poprawności kodu — jest mapą tego, co wymaga uwagi, oraz nośnikiem weryfikowalnych dowodów.

```text
Git (base..head)
  ├─► source/guard      chronione artefakty, build/CI, wyłączone testy, ubytek asercji
  ├─► source/java       indeks AST (Tree-sitter) + detektory Spring / HTTP / SQL / Kafka
  ├─► engine/triage     klasyfikacja: auto_acceptable vs manual_review_required
  └─► review screen     zdanie zmiany + lista kategorii + kod przed/po + decyzja
        └─► export / ci proof-carrying JSON bundle (SHA + 3 niezależności)
        └─► audit / digest  próbkowanie po merge'u i wykrywanie dryfu modułów
```

---

## Szybki start (Demo)

Bez repozytorium, klucza API i modelu:

```bash
go run ./cmd/changegraph demo
```

Ekran startuje od razu z podglądem `przed` i `po` wyrównanym linia do linii (`Order.java` otwiera się na pierwszej zmienionej linii z `total`), listą kategorii po lewej i kolumną ryzyk/pytań pliku.

| Klawisz | Efekt |
| --- | --- |
| `↑` `↓` | Wybór wiersza na liście albo zsynchronizowane przewijanie kodu |
| `Tab` / `Shift+Tab` | Przełączanie fokusu: lista → ryzyka pliku → kod |
| `→` | Otwarcie kolumny ryzyk i pytań wybranego pliku |
| `←` | Zamknięcie kolumny ryzyk (na wąskim ekranie `<80` kolumn: przełączenie `przed`/`po`) |
| `[` `]` | Przełączenie kategorii (`Cel`, `Zachowanie`, `Architektura`, `Dane`, `Kontrakty`, `Integracje`, `Runtime`, `Implementacja`, `Dowody`, `Ryzyka/Pytania`, `Coverage`) |
| `r` | Otwarcie formularza decyzji bez zasłaniania kodu |
| `q` / `Ctrl+C` | Wyjście |

---

## Review własnego repozytorium

Wymagany jest Git oraz zbudowana binarka `changegraph`. Opis zmiany korzysta z OpenRouter — klucz i model można podać zmiennymi środowiskowymi albo wpisać na ekranie startowym `tui` (zapisywane lokalnie w `.changegraph/openrouter.json` z uprawnieniami `0600`).

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
```

### Jedna komenda (w terminalu)

```bash
changegraph
```

- Jeśli nie ma zapisanej sesji — uruchamia `analyze` dla bieżącego zakresu (`HEAD~1..HEAD` albo `--base`/`--head`) i otwiera ekran review.
- Jeśli sesja istnieje — pyta na stderr `Nowa analiza? [t/n]` (`t`/`tak`/`y`/`yes` zleca nową analizę, `n`/`nie`/`no`/Enter otwiera zapisaną sesję).
- Poza terminalem zwraca błąd użycia (`USAGE`, kod wyjścia `2`).

### Ścieżka ręczna

```bash
changegraph init
changegraph analyze --base HEAD~1 --head HEAD
changegraph tui
```

Stan sesji, kolejki i audytów leży w `<repo>/.changegraph` (do nadpisania przez `--state-dir`). Inne repozytorium wskazujesz przez `--repo`.

### Zmienne środowiskowe modelu

| Zmienna | Znaczenie |
| --- | --- |
| `CHANGEGRAPH_OPENROUTER_API_KEY` | Klucz API OpenRouter |
| `CHANGEGRAPH_OPENROUTER_MODEL` | Identyfikator modelu |
| `CHANGEGRAPH_OPENROUTER_ENDPOINT` | Opcjonalny adres API (domyślnie `openrouter.ai` lub loopback) |
| `CHANGEGRAPH_MODEL_MAX_TOKENS` | Limit tokenów odpowiedzi (domyślnie `2000` dla adnotacji) |
| `CHANGEGRAPH_MODEL_TIMEOUT` | Timeout wywołania HTTP |
| `CHANGEGRAPH_BUDGET_LIMIT_MICROS` | Twardy limit kosztu w mikrojednostkach |

---

## Review by Exception (sprawdzaj checki, nie każdy diff)

Zgodnie z podejściem *Review the Checks Instead of Code* (`arXiv:2612.01434v1`), Change Graph rozróżnia rutynowe zmiany mieszczące się w autoryzowanych klasach od wyjątków wymagających uwagi człowieka:

- **Chronione artefakty (`protected`) i detektor obejść (`internal/source/guard`)** — deterministycznie (bez LLM i bez uruchamiania kodu repo) wykrywa zmiany w specyfikacjach, testach, konfiguracji build/CI, dodanie `@Disabled`/`@Ignore`, ubytek asercji oraz modyfikacje `equals`/`hashCode`/`compareTo`.
- **Autoryzowane klasy zmian (`class`) i odwracalność (`reversibility`)** — klasyfikacja `engine.TriageChange` zależy wyłącznie od faktycznego diffu, faktów grafu i dowodów (nigdy od opisu PR ani deklaracji agenta). Każda klasa wymaga jawnego `authorizedBy`, a klasa `irreversible` musi mieć weryfikację przed merge'em.
- **Trzy wymiary niezależności dowodów** — `authority` (check z `BASE` / zewnętrznej referencji, nie z `HEAD`), `execution` (nienaruszony build i harness testów) oraz `reasoning` (flaga `correlated_reasoning`, gdy ta sama rodzina modeli generowała kod i AI-review) plus progi adekwatności (np. `mutationScore`).
- **Proof-Carrying Evidence Bundle** — eksport JSON może nieść sekcję `proofBundle` weryfikowaną read-only przez `changegraph ci` (kod wyjścia `6` przy niespełnionej niezależności lub blokadzie).
- **Po merge'u: `audit` i `digest`** — nieblokujące próbkowanie automatycznie przyjętych zmian z 4 przyczynami ucieczki defektu (`inadequate_check`, `wrong_spec`, `env_assumption_violated`, `verification_infra_failure`) oraz wielocommitowy raport hot-pathów i dryfu granic między modułami.

Pełna składnia CGL, przykłady polityk i kody wyjścia: **[docs/REVIEW-BY-EXCEPTION.md](docs/REVIEW-BY-EXCEPTION.md)**.

---

## Polecenia CLI

Wspólne flagi: `--repo`, `--state-dir`.

| Polecenie | Co robi |
| --- | --- |
| `changegraph` | W terminalu: analiza zakresu i otwarcie ekranu review |
| `demo` | Gotowy ekran review bez repozytorium i klucza API |
| `init` | Weryfikuje repozytorium Git i tworzy katalog stanu |
| `analyze` | Zapisuje snapshot, otwiera sesję i zleca analizę lokalnemu workerowi |
| `tui` | Otwiera ekran review dla zapisanej sesji |
| `agent` | Buduje opis zmiany i zwraca JSON na stdout |
| `index` | Indeks zmienionych plików Java między rewizjami (wymaga CGO) |
| `status` | Stan sesji, snapshotu, zadania i feedbacku |
| `feedback --target ID --verdict correct\|incorrect\|missing` | Ocena konkretnego twierdzenia |
| `export --output plik --format json\|markdown\|cgl` | Deterministyczny eksport sesji (z opcjonalnym `proofBundle`) |
| `validate --file eksport.json` | Sprawdza zgodność eksportu ze snapshotem (`ARTIFACT_SHA`) |
| `ci --file raport.json --head SHA` | Read-only bramka CI: SHA, luki polityki i integralność `proofBundle` |
| `audit record` / `audit summary` | Zapis i podsumowanie nieblokujących audytów po merge'u (SQLite) |
| `digest --base SHA --head SHA` | Wielocommitowe podsumowanie hot-pathów i dryfu granic modułów |
| `resume` | Wznawia zapisane zadanie analizy z checkpointu |
| `serve` | Uruchamia lokalnego workera do czasu przerwania |
| `doctor` | Lokalny raport diagnostyczny (nic nie wysyła) |
| `mcp` | Semantyczne API po stdio (MCP) |
| `version` | Wersja binarki |

Każdy błąd na stderr zwraca stabilny kod oraz sugerowaną następną czynność (`next: ...`).

---

## Struktura repozytorium

```text
cmd/changegraph/      punkt wejścia CLI, kompozycja workera, demo i komenda review
internal/
  review/             kanoniczny model domeny (Graph, Node, Edge, Evidence, Provenance)
  definition/         kompilator polityk CGL (obligations, protected artifacts, authorized classes)
  source/             kolekcja Git, indeks Java (Tree-sitter), detektory i source/guard
  engine/             sesje, coverage, triage, adekwatność, decyzje, invalidation, audyty
  agent/              weryfikator grafu autora i ocena 3 wymiarów niezależności
  walk/               graf bazowy, wyrównanie diffu, adnotacje modelu, demo i digest
  tui/                ekran review (Bubble Tea v2 / Lip Gloss v2), baner triage, formularz decyzji
  presentation/       deterministyczne eksporty (JSON/Markdown/CGL) i ProofBundle
  cli/                komendy Cobra, bramka CI, audit, digest, doctor
  adapters/           SQLite (sesje, budżet, checkpointy, audyty), OpenRouter, MCP stdio
  transport/localapi/ lokalne HTTP API między CLI/TUI/MCP a workerem
  worker/             lifecycle i lock pojedynczego procesu writera
docs/                 dokumentacja produktu, kontraktów, review-by-exception i plany
build/                konfiguracja pakowania i release manifest schema
evals/                fixtures i kwalifikacje jakościowe
```

---

## Budowa i testy

Wymagane Go `1.27.1` (zgodnie z `go.mod`). Zbudowana binarka nie wymaga Go ani JDK; do zbierania diffów potrzebny jest Git. Polecenie `index` wymaga CGO oraz kompilatora C (bez CGO zwraca `CGO_REQUIRED`).

```bash
# Budowa (Linux / macOS)
go build -trimpath -o bin/changegraph ./cmd/changegraph

# Budowa (Windows PowerShell)
go build -trimpath -o bin\changegraph.exe .\cmd\changegraph

# Testy
go test ./...

# Deterministyczny guard bez CGO
CGO_ENABLED=0 go test ./internal/source/guard -count=1
```

---

## Dokumentacja

- [docs/REVIEW-BY-EXCEPTION.md](docs/REVIEW-BY-EXCEPTION.md) — polityki `protected` / `class`, 3 niezależności, `ProofBundle`, `audit` i `digest`
- [docs/README.md](docs/README.md) — pełny indeks dokumentacji projektu
- [docs/PRD.md](docs/PRD.md) — wymagania funkcjonalne (`FR01–FR26`), semantyka coverage i warunki gotowości
- [docs/CONTRACTS.md](docs/CONTRACTS.md) — architektura i kontrakty między modułami
- [docs/KEYBINDINGS.md](docs/KEYBINDINGS.md) — pełna mapa skrótów klawiaturowych
- [AGENTS.md](AGENTS.md) — zasady pracy nad kodem tego repozytorium

## Zakres

Narzędzie lokalne dla jednej osoby i jednego repozytorium na sesję. Nie uruchamia kodu analizowanego repozytorium, nie modyfikuje kodu, nie merguje PR-ów i nie wysyła telemetrii.

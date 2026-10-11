# changegraph (reviewslice)

Produkt **Change Graph** — narzędzie do review zmian Java/Spring (Go, TUI). To repozytorium zawiera kod oraz **development harness**: karty zadań, manifesty kontekstu, handoffy i procedury dla agentów w Cursor.

Pełna dokumentacja produktu (PRD, plan 70 kart, QA): [docs/README.md](docs/README.md).

## Szybki start (ludzie)

Wymagania: Go zgodne z `go.mod` (patrz [cmd/changegraph/main.md](cmd/changegraph/main.md)).

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
go test ./...
```

CI (gofmt, vet, test): [.github/workflows/check.yml](.github/workflows/check.yml).

## Dwa harnessy — nie mieszaj

| Harness | Cel |
|--------|-----|
| **Development** | Budowa produktu: małe karty `T01`–`T70`, kontrakty, checki, handoffy między kartami. |
| **Runtime** | Analiza cudzego repo → graf (read-only, osobne role). Opis: [docs/HARNESS.md](docs/HARNESS.md) §1. |

Instrukcje dla modeli w każdej sesji Cursor: **[AGENTS.md](AGENTS.md)** (routing, budżet kontekstu, handoff).

## Jak korzystać z development harnessu

### Gdzie co leży

| Ścieżka | Rola |
|---------|------|
| [docs/tasks/Tnn.md](docs/tasks/) | Karta planistyczna: wynik, port, kryteria, zakres plików. |
| [docs/contexts/Tnn.json](docs/contexts/) | Manifest loadera: `allowedPaths`, `requiredChecks`, fazy (`phases`), wejścia od innych kart. |
| [docs/contexts/Tnn/](docs/contexts/) | Małe **pakiety etapów** (`NN-*.md`) — to ładujesz do promptu, nie całą kartę naraz. |
| [docs/TASK-MANIFEST.json](docs/TASK-MANIFEST.json) | Graf zależności i indeks wszystkich kart (dla człowieka / koordynatora). |
| [docs/HANDOFF-CONTRACT.md](docs/HANDOFF-CONTRACT.md) | Format `handoffs/Tnn/*.json` (contract, fixture, evidence, handoff). |
| [handoffs/Tnn/](handoffs/) | Artefakty przekazania między kartami. |

Protokół kontekstu (16k, checkpointy): [docs/CONTEXT-PROTOCOL.md](docs/CONTEXT-PROTOCOL.md).

### Ręczna praca z agentem (jedna karta / jeden etap)

1. Wybierz kartę, której **blockery** są spełnione (zależności w `TASK-MANIFEST` + status w `docs/contexts/Tnn.json`).
2. W Cursor **Agent** (tryb z edycją plików i terminalem) otwórz czat w tym repo — `AGENTS.md` jest ładowany jako reguła projektu.
3. Użyj gotowego polecenia slash **`/task`** (definicja: [.cursor/commands/task.md](.cursor/commands/task.md)):

   ```text
   /task T03
   ```

   lub konkretny etap:

   ```text
   /task T03.1
   ```

4. Agent powinien: zaimplementować tylko pliki z **`allowedPaths`**, uruchomić **`requiredChecks`**, przy zielonych checkach zrobić **review-diff** (read-only), zapisać **handoff** — bez oznaczania całej karty `done`, jeśli spec tego nie przewiduje.

Alternatywa bez slash command — jedna wiadomość, np.:

```text
Zrób etap T03.1 według docs/contexts/T03.json i pakietu contexts/T03/01-main.md.
Rola z manifestu. Tylko allowedPaths. Uruchom requiredChecks i handoff.
```

### Zasady, które agent musi respektować

- Nie wczytywać całego PRD/QA/HARNESS do każdego zadania.
- Nie zaliczać testów, których nie uruchomił (brak wymyślonego `PASSED`).
- Zmiany tylko w `allowedPaths` aktywnej karty/etapu.
- Idiomy Go: [docs/GO-DESIGN.md](docs/GO-DESIGN.md).

## Autopilot w Cursor („pracuj”)

Autopilot to **tryb koordynowany**: Ty dajesz sygnał startu; agent sam wybiera kolejną kartę, odpala **jednego subagenta na kartę** (liniowo, synchronicznie), robi checki, **commit po ukończonej karcie** i pisze do Ciebie **tylko przy blockerze**.

### Wymagania

- Projekt otwarty w **Cursor** z włączonym **Agent** (model z dostępem do terminala i edycji plików).
- Repo z sklonowanym `changegraph` / `reviewslice` i działającym `go test ./...` lokalnie (opcjonalnie, ale ułatwia debug).
- Zasady z **AGENTS.md** i ustalona polityka commitów (poniżej).

### Jak uruchomić

1. Otwórz **nowy czat Agent** w tym workspace (żeby kontekst był „świeży” na długą serię kart).
2. Napisz np.:

   ```text
   pracuj
   ```

   Opcjonalnie zawęź zakres:

   ```text
   pracuj — tylko karty E0
   pracuj T01
   pracuj do pierwszego blockera
   ```

3. Koordynator czyta **[handoffs/autopilot-ledger.md](handoffs/autopilot-ledger.md)** (kolejka, historia commitów, ostatnia karta), robi krótki **reconcile** statusów z kodem i startuje następną kartę.

### Czego oczekiwać w trakcie

| Zachowanie | Opis |
|------------|------|
| Cisza | Między kartami nie dostajesz raportów „co dalej?” — agent leci kolejką. |
| Jeden subagent / karta | Implementacja w izolowanym subagenicie z pełnym pakietem karty (bez historii czatu). |
| Commit | **Jedna ukończona karta = jeden commit** (hooki pre-commit bez `--no-verify`). |
| Bez push/PR | Dopóki wyraźnie nie poprosisz (`push`, `zrób PR`). |
| Kontakt | Tylko przy **BLOCKED**: brak decyzji, secretów, czerwone checki po poprawkach, sprzeczny spec, brak artefaktu od innej karty. |

### Przydatne komendy poza autopilotem

```text
pracuj
/status autopilota          → podsumowanie z ledgera (jeśli poprosisz)
stop                        → zatrzymaj po bieżącej karcie
commituj tylko T03          → jednorazowa karta bez pełnej kolejki
```

(Słowo **`stop`** i warianty to konwencja z czatu — agent powinien dokończyć bieżącą kartę albo przerwać na najbliższym bezpiecznym punkcie, zależnie od tego, co napiszesz.)

### Gdzie śledzić postęp

- **Git log** — commity z opisem karty (`Tnn: …`).
- **[handoffs/autopilot-ledger.md](handoffs/autopilot-ledger.md)** — aktywna karta, historia, notatki reconcile.
- **`docs/contexts/Tnn.json`** — pole `status` (aktualizowane po dowodach, nie „na oko”).
- **`handoffs/Tnn/`** — contract / fixture / evidence / handoff dla konsumentów.

## Dla modeli (skrót)

1. Przeczytaj [AGENTS.md](AGENTS.md).
2. Jedna aktywna karta + jeden etap z `docs/contexts/Tnn.json`.
3. Pakiet etapu z `docs/contexts/Tnn/`, nie duplikuj `docs/tasks/Tnn.md` w promptcie.
4. Handoff wg [docs/HANDOFF-CONTRACT.md](docs/HANDOFF-CONTRACT.md).
5. W trybie autopilot: aktualizuj [handoffs/autopilot-ledger.md](handoffs/autopilot-ledger.md), commit po karcie, nie pytaj użytkownika między kartami.

## Linki

- [Harness i role (pełna spec)](docs/HARNESS.md)
- [Plan implementacji i lista kart](docs/IMPLEMENTATION-PLAN.md)
- [Kontrakty domenowe](docs/CONTRACTS.md)

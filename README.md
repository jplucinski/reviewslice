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

## Review własnego repozytorium

W terminalu jedna komenda zleca analizę i otwiera talię:

```bash
changegraph
```

Gdy nie ma zapisanej sesji, komenda zleca analizę bieżącego zakresu i otwiera talię. Gdy sesja jest, na stderr pyta `Nowa analiza? [t/n]`. `t`, `tak`, `y` albo `yes` zleca nową analizę. `n`, `nie`, `no` albo sam Enter otwiera zapisaną sesję. Poza terminalem ta komenda zwraca błąd użycia. `--base` i `--head` działają tak samo jak przy `tui`.

Ręcznie:

```bash
changegraph init
changegraph analyze
changegraph tui
```

## Dwa harnessy — nie mieszaj

| Harness | Cel |
|--------|-----|
| **Development** | Budowa produktu: małe karty `T01`–`T70`, kontrakty, checki, handoffy między kartami. |
| **Runtime** | Analiza cudzego repo → graf (read-only, osobne role). Opis: [docs/HARNESS.md](docs/HARNESS.md) §1. |

Instrukcje dla modeli w każdej sesji Cursor: **[AGENTS.md](AGENTS.md)**. Czat z użytkownikiem jest koordynatorem: jedna karta albo jeden etap idzie do jednego subagenta.

## Jak korzystać z development harnessu

### Gdzie co leży

| Ścieżka | Rola |
|---------|------|
| [docs/tasks/Tnn.md](docs/tasks/) | Karta planistyczna: wynik, port, kryteria, zakres plików. |
| [docs/contexts/Tnn.json](docs/contexts/) | Manifest: agent czyta z niego tylko `allowedPaths` i `requiredChecks`. |
| [docs/contexts/Tnn/](docs/contexts/) | Pakiety etapów na dysku. Agent czyta jeden plik tylko przy ID etapu (`T03.1`) i pomija w nim sekcję budżetu. |
| [docs/TASK-MANIFEST.json](docs/TASK-MANIFEST.json) | Graf zależności i indeks wszystkich kart (dla człowieka / koordynatora). |
| [docs/HANDOFF-CONTRACT.md](docs/HANDOFF-CONTRACT.md) | Format `handoffs/Tnn/*.json`. Agent zapisuje handoff tylko na osobną prośbę. |
| [handoffs/Tnn/](handoffs/) | Artefakty przekazania między kartami, poza zwykłą sesją implementacji. |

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

4. Koordynator nie wczytuje karty. Odpala **jednego subagenta** na to ID. Subagent pisze tylko w **`allowedPaths`** i poprawia kod, aż **`requiredChecks`** skończą się kodem 0. Do czatu wraca id, komenda i exit code. Review i handoff tylko na osobną prośbę.

Alternatywa bez slash command — jedna wiadomość, np.:

```text
Zrób T03 według docs/tasks/T03.md. Tylko allowedPaths. Uruchamiaj requiredChecks, aż exit code będzie 0.
```

### Zasady, które agent musi respektować

- Jedna karta na sesję. Check, którego nie uruchomił, zostaje pending.
- Zmiany tylko w `allowedPaths` aktywnej karty.
- Brakujący typ: stop i nazwa braku, bez dopisywania API przyszłej karty.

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
| Jeden subagent / karta | Implementacja w izolowanym subagencie: karta, `allowedPaths` i check, bez historii czatu. |
| Commit | **Jedna ukończona karta = jeden commit** (hooki pre-commit bez `--no-verify`): kod, `status` w `docs/contexts/Tnn.json` i wiersz ledgera. |
| Bez push/PR | Dopóki wyraźnie nie poprosisz (`push`, `zrób PR`). |
| Kontakt | Tylko przy **BLOCKED**. Wiadomość kończy się jedną decyzją tak/nie i ścieżką albo brakiem, który odblokowuje. Inna odpowiedź powtarza tę decyzję i nie poszerza `allowedPaths`. |
| Pauza | `pause` / `stop` zapisuje `git status --short` w ledgerze i commituje tylko ledger. Niedokończona karta nie jest `done`. |

### Przydatne komendy poza autopilotem

```text
pracuj
/status autopilota          → podsumowanie z ledgera (jeśli poprosisz)
stop                        → zatrzymaj po bieżącej karcie
commituj tylko T03          → jednorazowa karta bez pełnej kolejki
```

`pause` i `stop` przerywają na najbliższym bezpiecznym punkcie i zostawiają w ledgerze `git status --short`.

### Bramki przed subagentem

- Karta, która zastępuje stub, ma w `allowedPaths` test konsumenta ze starą asercją. Brak tej ścieżki zatrzymuje kolejkę: `Dodać <ścieżka> do allowedPaths tej karty? tak/nie`.
- Kwalifikacja z `command: null` startuje, gdy pakiet nazywa komendę próby. Inaczej karta zostaje `planned`, a BLOCKED nazywa brakującą komendę, host albo fixture.

### Gdzie śledzić postęp

- **Git log** — commity z opisem karty (`Tnn: …`).
- **[handoffs/autopilot-ledger.md](handoffs/autopilot-ledger.md)** — krótka notatka: aktywna karta, ostatni check, blocker.

## Dla modeli (skrót)

1. Przeczytaj [AGENTS.md](AGENTS.md). Czat z użytkownikiem nie implementuje karty.
2. Jedna karta albo jeden etap = jeden subagent. Prompt mówi, że jest wykonawcą i nie odpala kolejnego.
3. Wykonawca czyta `docs/tasks/Tnn.md` i z manifestu tylko `allowedPaths` oraz `requiredChecks`. Check do exit code 0. Koordynator dostaje id, komendę i exit code.
4. W trybie autopilot: przed subagentem sprawdź bramki w [handoffs/autopilot-ledger.md](handoffs/autopilot-ledger.md). Po zielonym checku jeden commit (kod, status, wiersz ledgera), bez pytania między kartami.

## Linki

- [Harness i role (pełna spec)](docs/HARNESS.md)
- [Plan implementacji i lista kart](docs/IMPLEMENTATION-PLAN.md)
- [Kontrakty domenowe](docs/CONTRACTS.md)

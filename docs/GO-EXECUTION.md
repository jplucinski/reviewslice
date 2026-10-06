# Kontrakty wykonawcze Go

Ten dokument uzupełnia GO-DESIGN i CONTRACTS o decyzje potrzebne do wykonania kart. Kod produktu pozostaje planned. Model ładuje własny wiersz typów oraz właściwy fragment; nie potrzebuje całego dokumentu.

## 1. Repozytorium i kierunek importów

```text
go.mod / go.sum
cmd/changegraph/                 main.go, app.go, serve.go; composition root
internal/
  review/                       typy domeny, graf, identyfikatory
  source/                       katalog i fakty, bez importowania własnych podpakietów
    git/                        collector i snapshot reader
    java/                       parser, resolver, detektory
    pipeline/                   składa git/java/evidence w jeden wynik
  cgl/                          parser/formatter; AST autora
  definition/                   IR, schema, policy, semantic validator
  analysis/                     ModelClient, context, facts/interpretation, retry, budget gate
  engine/                       session contracts, komendy, coverage, jobs/recovery
  presentation/                 projekcje, nawigacja i evidence
  adapters/
    openrouter/                 implementuje analysis.ModelClient
    sqlite/                     implementuje engine.SessionStore i analysis.BudgetLedger
    mcp/                        mapuje MCP na agent.Service
  worker/                       lifecycle/discovery/OS lock; przyjmuje http.Handler
  transport/localapi/           HTTP JSON DTO, server/client, później events
  cli/                          komendy Cobra
  tui/                          Bubble Tea Model/Msg/Cmd i komponenty
  agent/                        semantyczne operacje agenta i verifier
  harness/                      manifesty i routing, bez zależności od UI/transportów
  eval/                         pomiary jakości
assets/                         schematy/prompty/defaults włączane przez go:embed
evals/                          datasets, scenariusze E2E, kwalifikacja
build/                          packaging i release
```

Jeden moduł i jeden executable. `internal` ogranicza publiczną powierzchnię; nie tworzymy `pkg`, dopóki nie ma rzeczywistego odbiorcy biblioteki. `_test.go` leży obok kodu, fixtures w `testdata`; szersza kwalifikacja jest w `evals`. Pliki `*_windows.go` i `*_unix.go` zawierają tylko różnice platformowe. Kompilację/build tags Unix określa T64.

Kierunki: source → review; source/git i source/java → source/review; source/pipeline → source/git + source/java + source. Definition → review/source, CGL → definition/review. Analysis → source/review/definition/harness; engine → review/definition/source/analysis. Presentation → engine/review/source. Adaptery → konsumenci interfejsów; konsumenci nigdy nie importują swoich adapterów. Worker lifecycle otrzymuje handler i callbacks, nie importuje CLI/TUI. Localapi server mapuje do engine/presentation; klient używa tego samego wersjonowanego DTO. CLI/TUI/agent konsumują localapi; czysta nawigacja może używać presentation bez uruchamiania jego serwisu. Composition root importuje potrzebne implementacje i wstrzykuje je jawnie.

Nie jest to wymóg interfejsu dla każdej struktury. Konkretną strukturę przekazujemy tam, gdzie nie potrzebujemy innej implementacji. Interfejs powstaje na granicy używanej przez rzeczywistego konsumenta: ModelClient, SessionStore, BudgetLedger, SourceReader. Adapter sqlite może importować engine/analysis; test engine używający sqlite jest wtedy w `package engine_test`, aby nie tworzyć cyklu testowego. Analogicznie test analysis z OpenRouter jest zewnętrzny albo używa lokalnego fake.

## 2. Właściciele typów i kontraktów

| Typy/port | Plik i producent | Pierwsi konsumenci |
|---|---|---|
| Typowane ID, SnapshotRef, SourceRef, Provenance, ErrorCode | review/ids.go, types.go, errors.go — T05 | T06, T61 |
| Graph/Node/Edge/Assessment/Evidence, decyzje i rekordy wymagań grafu | review/graph.go, evidence.go, requirements.go — T06 | T11, T62 |
| ReviewDefinition/ReviewPolicy i reguły aplikowalności | definition/policy.go — T11 | T07, T62 |
| Document/AST/Diagnostic CGL | cgl/parse.go — T09, gramatyka T08 | T10 |
| ChangeSet/Catalog/LanguageProfile/DependencyIndex/Fact/FactBatch/MigrationSource | source/types.go, facts.go — T61 | T12–T18, T59 |
| SnapshotReader/CollectOptions/RevisionRange | source/git/read.go, collect.go — T12 | T13, T14, T63 |
| SessionID/Version/SessionAggregate, Mutation, Actor, CommandResult i C5 DTO, SessionStore/CheckpointStore | engine/types.go, store.go — T62 | T28, T29 |
| ModelClient/Request/Response/ProviderError, token/usage/cost metadata | analysis/model.go — T20 | openrouter T20, T66/T67 |
| Task/Budget/ContextPackage | analysis/context_types.go — T19 | T21, T22, T23 |
| OutgoingPolicy/OutgoingPackage | analysis/secrets.go — T21 | T67 |
| analysis.Service, Fragment/ValidatedFragment | analysis/service.go — T22; fragment.go — T23 | T24, T25 |
| BudgetLedger/Reservation/Settlement/BudgetState | analysis/budget.go — T66 | sqlite budget T66, gate T67 |
| PriceSource/PriceQuote i ModelGate | analysis/pricing.go, model_gate.go — T67 | T22, composition root T65 |
| Job/AnalysisTask/JobRef i AnalysisRunner | engine/jobs.go — T25 | T26, T34, T65 |
| ReviewView/ViewQuery i presentation.Service | presentation/view.go — T36 | T69, T65 |
| NavigationState/NavigationCommand/EvidenceView/SourceReader | presentation/navigation.go, evidence.go — T69 | T40/T41, T65 |
| Endpoint/Config/discovery record | worker/discovery.go, lifecycle.go — T64 | T65, T38 |
| Request/Response/error envelope oraz typed payloads HTTP | transport/localapi/types.go — T65 | T38/T39/T45/T46 |
| Manifest/Handoff/RolePermissions | harness/manifest.go, permissions.go — T03 | T68, T24 |

W pełnych sygnaturach kwalifikuj typ z innego pakietu, np. `source.FactBatch`, `engine.SessionID`, `definition.ReviewDefinition`. Skrócona sygnatura w opisie karty odwołuje się do tego właściciela. Nie kopiuj typu pod nową nazwą. DTO C5 są zadeklarowane w T62 przed service; implementacje konkretnych komend dostarczają T29/T31/T32/T33/T35. Payload protokołu HTTP jest osobnym adapter DTO z mapowaniem, nie aliasem całej domeny.

### Kontrakt zapisu przed SQLite

T62 definiuje `SessionStore.Commit(ctx context.Context, mutation Mutation) (CommandResult, error)` oraz `Load(ctx context.Context, id SessionID) (SessionAggregate, error)`. Mutation zawiera nowy aggregate, expected version, command ID, hash kanonicznego payload i wynik do zachowania. Kolejność w jednej transakcji:

1. Istnieje command ID + zgodny hash: zwróć zapisany wynik, bez sprawdzania aktualnej wersji i bez drugiej mutacji.
2. Istnieje command ID + inny hash: IDEMPOTENCY_CONFLICT.
3. Nowe command ID + niezgodna expected version: VERSION_CONFLICT.
4. Zapisz aggregate, nową wersję, command ID/hash i wynik atomowo. Potwierdź dopiero po commit.

T28 implementuje ten kontrakt i CheckpointStore na dysku. T29 implementuje service na gotowym interfejsie. Graph/requirements/decisions są typami wcześniejszego T06; nie trzeba tworzyć przyszłego service, aby skompilować adapter.

## 3. Worker i lokalny protokół

T64 dostarcza proces, OS lock i discovery. T65 dostarcza handler oraz klienta; T38 dopina komendy Cobra. Testy przed T38 używają helper executable uruchamiającego te same funkcje Go. Dzięki temu proces/transport ma test niezależny od gotowego CLI.

HTTP JSON wyłącznie na `127.0.0.1:<port>`:

| Endpoint | Operacja |
|---|---|
| GET /v1/health | Protocol major, instanceID, readiness; wymaga poświadczenia |
| POST /v1/commands | Envelope commandId/expectedVersion/sessionId/kind + typed payload |
| POST /v1/queries | sessionId/kind + typed query payload, cursor max100 |
| GET /v1/events | Dodawane T49: lastVersion, ograniczony bufor, resync-required przy luce |

Request/Response mają protocol/schema version, correlation ID i snapshot/graphVersion stosownie do sesji. Response: data albo publiczny error z code/retryable/suggestedAction. `CreateSession` nie wymaga istniejącego sessionId; `RequestAnalysis` zwraca jobId, a status jest query. Limit request body 1 MiB, listy default50/max100; większy import/eksport korzysta z kontrolowanego pliku lub porcjowania z walidacją, nie ze zwiększania limitu bez decyzji. Nie przesyłamy całego repo w lokalnej komendzie.

Komendy T65: create_session, request_analysis, cancel_job, resume_job, record_decision, record_visit, record_feedback, update_snapshot, propose_decision. Zapytania: get_session, get_job, get_view, get_node, get_evidence, get_coverage. Dodatkowe operacje backup/restore/doctor i author import są podłączane przez właścicieli późniejszych kart; wire enum i capability list są aktualizowane w tym samym tasku. Nie wystawiamy niedziałających operacji jako wspieranych.

Auth jest sprawdzane przed payload dispatch. Oddzielne losowe poświadczenia human/agent są mapowane po stronie workera na Actor/AgentPrincipal. MCP otrzymuje tylko agent credential. Pole authorKind od klienta nie nadaje uprawnień. Poświadczenia/discovery są prywatne dla użytkownika (POSIX permissions lub Windows DACL). Agent z pełnym dostępem do konta OS pozostaje poza gwarancją rozdzielenia tożsamości opisaną w CONTRACTS. Nie obiecujemy kryptograficznego dowodu, że klawisz nacisnął człowiek.

Discovery publikuje port, protocol version, instanceID i credential file references atomowo po uzyskaniu lock i recovery. Klient nie ufa samemu PID; wykonuje handshake. Major mismatch odrzucany z instrukcją upgrade. Nie ma CORS ani browser-origin dostępu; klient nie podąża za redirect. Token nie jest argumentem procesu ani częścią logu. StartOrConnect dwóch klientów kończy się jednym writerem; zapytania/readiness nie otwierają alternatywnej bazy.

Lost response obsługujemy ponowieniem tej samej command ID i payload. Timeout klienta nie oznacza automatycznie rollback komendy już zatwierdzonej. Polling job jest bazowym mechanizmem T65. T49 dodaje events; luka/slow consumer/restart wymagają resync view, nie nieograniczonej kolejki ani zatrzymania writera.

## 4. Fakty źródłowe przed analizą

T61 definiuje wspólne typy. T12 reader identyfikuje źródła po snapshot/side/path/hash; T13 chroni wszystkie odczyty. T14 kataloguje także niezmienione pliki potrzebne do lokalnych zależności/testów, z limitem i omissions. T59 rozwiązuje tylko jednoznaczne lokalne referencje; złożone overload/type inference i dynamiczna semantyka pozostają unknown.

T63 orkiestruje collector → index → resolve → Spring/contracts/data → evidence. Orkiestrator mieszka w `source/pipeline`, żeby nadrzędny `source` nie importował podpakietów, które importują jego typy. T19 przyjmuje Catalog i FactBatch. T22 zachowuje deterministic facts podczas ekstrakcji modelu. Podstawowy fixture integracyjny zawiera transakcję, endpoint/event, constraint/migrację oraz niezmieniony test; każdy wynik dociera z source refs do analizy. Samo przejście unit tests detektorów nie zalicza integracji.

## 5. Koszt, retry i restart

Produkcyjna ścieżka: analysis service → ModelGate → openrouter.Client. ModelGate wykonuje PrepareOutgoing, PriceSource.Quote, BudgetLedger.Reserve, HTTP, BudgetLedger.Settle. Retry T26 wywołuje tę samą bramkę z nowym attemptID; transport nie ma własnego retry. Nie eksportujemy drugiej produkcyjnej ścieżki omijającej gate.

T66 przechowuje kwoty jako integer micro-USD oraz limit/spent/reserved i historyczne próby. Atomowa rezerwacja jest współdzielona przez wszystkie zadania tej analizy. `spent + reserved + nowa rezerwacja <= limit` jest warunkiem wysłania. Potwierdzony wynik aktualizuje settled raz. Utrata odpowiedzi, timeout i unknown usage zachowują pełną rezerwację także po restarcie. Nie zwalniamy jej na podstawie samego anulowania context.

T67 PriceQuote zawiera wersję/czas ważności, dopuszczony model/provider scope, konserwatywny limit wszystkich naliczanych tokenów i upperCostMicros. Wycena musi obejmować każdą dozwoloną trasę providera; model/routing nie może cicho wyjść poza nią. Źródło cen stanowi wersjonowany profil konfiguracji kwalifikowany w T27; aktualizacja profilu jest jawna. Jeżeli nie można ustalić wiarygodnej górnej ceny, tryb hard cap odmawia przed HTTP z PRICING_UNAVAILABLE. Limit tokenów nie zastępuje pieniężnego. Ograniczenie jest kontrolą dopuszczania requestów według ważnego profilu cen, a nie obietnicą zachowania billing systemu dostawcy poza jego kontraktem.

Każdy retry i schema repair zużywa własną rezerwację. Po rozliczeniu mniejszego kosztu różnica wraca do dostępnego salda. Wynik przekraczający wycenę zapisuje rzeczywisty koszt i zatrzymuje dalsze requesty jako PRICING_MISMATCH; wymaga korekty profilu. Wydanie domyślnie wymaga skonfigurowanego limitu; nie przełącza się samodzielnie w tryb bez limitu. Real smoke T20 jest odrębną syntetyczną próbą z jawnym zewnętrznym limitem; pełną produkcyjną bramkę odbiera T67/T65.

Test minimalny: limit100, dwie równoległe próby po70 → dokładnie jedna rezerwacja i jedno HTTP. Po timeout jej70 pozostaje reserved także po ponownym otwarciu DB. Brak ceny i sekret zablokowany przez outgoing policy →0 HTTP. Settlement/replay nie naliczają ponownie. Te przypadki są częścią Q66/Q67, a pełny retry/repair sprawdza Q26.

## 6. Zakres kart i QA

T03 tworzy manifest validator; T68 pliki AGENTS/roles/development skills; T24 runtime prompts/schemas/skills; T48 opakowanie integracji hosta. T69 tworzy Navigate/GetEvidence w presentation. T40/T41 używają gotowych funkcji przez Bubble Tea i local API; nie deklarują metod obcego pakietu.

Każda karta wymienia producentów wejść, pliki i nazwany test albo konkretną kwalifikację. Go checks: gofmt, go vet, go test właściwego pakietu; race dla współbieżności, procesowe próby dla worker/transport, fuzz dla parserów. Exit0 bez rzeczywiście wykonanych przypadków nie spełnia kryterium. Pełny produkt wymaga wszystkich 70 kart; T58 ma wszystkie pozostałe jako bezpośrednie lub pośrednie poprzedniki.

Domyślny pakiet ma jedną kartę, właściwe typy i fragment kontraktu. Jeżeli wejścia przekraczają limit HARNESS16k, manifest wskazuje minimalne podfragmenty lub karta jest dzielona przed wykonaniem. Nie traktujemy 12h jako gwarancji: przekroczenie zakresu/niepewności uruchamia jawny split i aktualizację estymacji, bez obcinania wymagań GA.

## Projekt klawiatury
[KEYBINDINGS](KEYBINDINGS.md) jest jedyną normatywną mapą klawiszy i priorytetu zdarzeń. T70 tworzy registry/ActionID/InputScope/help, T40/T41 nawigację i viewport, T42 formularze/quit, T43 terminal qualification, T44 search/filter/palette. Wspólny rejestr używa Bubbles key.Binding; jeden event jest konsumowany raz.

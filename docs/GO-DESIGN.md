# Idiomatyczne Go — decyzje wykonawcze

Status: zatwierdzony kierunek planu; kod i kwalifikacja bibliotek pozostają do wykonania. Ten dokument zastępuje poprzednią propozycję implementacji JVM. Java/Spring to język analizowanego repo, Go to język produktu. Zakres obejmuje pełne wydanie opisane w PRD.

## 1. Układ i granice
Jeden `go.mod` i jeden executable z `cmd/changegraph`. Pakiety `internal/review`, `definition`, `cgl`, `source`, `analysis`, `engine`, `presentation`, `cli`, `tui`, `agent`, `eval`, `harness` oraz adaptery `internal/adapters/{openrouter,sqlite,mcp}`. `source/git` i `source/java` są specjalizacjami kolektora. Nie tworzymy wielomodułowego odpowiednika Maven ani wspólnego worka `contracts`.

`cmd/changegraph` wstrzykuje konfigurację i zależności. Engine i analysis określają małe interfejsy konsumentów; adapter spełnia je przez metody, bez dziedziczenia. TUI/CLI/MCP korzystają z tych samych komend/projekcji. Typy domeny należą do `review`; DTO transportów są prywatne dla adapterów i mapowane na domenę. Unikamy cykli importów i globalnego service locator.

Worker uruchamia się jako `changegraph serve`, osobny proces tego samego executable. Jest jedynym writerem SQLite. Klienci łączą się przez lokalne API: loopback, losowy port i token z pliku ograniczonego do użytkownika. TUI zamknięte podczas analizy nie zabija workera. To lokalny produkt single-user, bez frameworka mikrousług.

## 2. Reguły idiomatycznego Go
- Krótkie nazwy pakietów, bez sufiksów Manager/Impl/Factory dla każdej odpowiedzialności. Konstruktor `New` tylko gdy trzeba walidować konfigurację lub utworzyć zasoby. Zero value użyteczny, gdzie to naturalne.
- Małe struktury i funkcje; interface powstaje u rzeczywistego konsumenta. Nie definiujemy interfejsu dla każdej struktury ani hierarchii typów abstrakcyjnych. `analysis.ModelClient` ma jedną metodę; produkcyjny adapter to `*openrouter.Client`.
- `context.Context` jest pierwszym argumentem I/O lub długiej anulowalnej operacji; nie przechowujemy go w strukturze. Czysty parser/formatter/coverage nie potrzebuje context. Wynik `(T, error)`, jawna diagnostyka dla wadliwego wejścia; brak panic jako obsługi błędów użytkownika.
- Błąd z kontekstem przez `fmt.Errorf("...: %w", err)`, sprawdzanie `errors.Is/As`. Publiczne kody błędów mapuje transport; brak string matching i surowego stack trace w odpowiedzi.
- Każda goroutine ma właściciela, limit i warunek zakończenia. Context, kolejka i synchronizacja służą konkretnym zadaniom; nie kopiujemy klas Future ani nie używamy kanału dla każdej funkcji. Shutdown czeka na zasoby i goroutines. Worker kontroluje concurrency i koszt.
- `defer Close` po skutecznym otwarciu zasobu; błędy zapisu/commit nie są ignorowane. HTTP body, rows, pliki, Tree-sitter tree/query/cursor są zamykane we właściwym lifetime. Stanu UI nie modyfikują goroutines.
- Typowane DTO i enums; `map[string]any` tylko na uzasadnionej granicy protokołu. Stabilne JSON field names i wersjonowane schema. Time/clock wstrzykujemy wyłącznie tam, gdzie testujemy czas; nie tworzymy wielkiego systemu mocków.
- `_test.go` przy pakiecie, `t.Run` dla wariantów, `testdata` i jawne golden fixtures. Testujemy zachowanie domeny; fake/stub na granicach HTTP/store/host. Gofmt i go vet obowiązkowe; race/fuzz/benchmark tam, gdzie odpowiadają realnemu ryzyku.

Te zasady opierają się na [Effective Go](https://go.dev/doc/effective_go) oraz [oficjalnym układzie modułów](https://go.dev/doc/modules/layout); konkretne granice są decyzją tego produktu.

## 3. Biblioteki i kontrola wersji
| Obszar | Wybór | Uzasadnienie i kwalifikacja |
|---|---|---|
| Toolchain | Go; punkt startowy 1.27.1 | T02 sprawdza aktualną wspieraną stabilną wersję, przypina toolchain w CI i minimalny go directive zgodny z modułami. Bez main/latest w release. |
| TUI | `charm.land/bubbletea/v2` | Model/Update/Cmd/Msg; nie używamy API v1. |
| Layout/style | `charm.land/lipgloss/v2` | Kolumny, szerokość, style i kontrola no-color. |
| Komponenty | `charm.land/bubbles/v2` | Viewport, textinput, spinner i list tam, gdzie pasują; nawigacja domenowa własna. |
| CLI | `github.com/spf13/cobra` | Komendy/help/completion; jedna konfiguracja z flags/env/pliku, bez Viper jako domyślnej dodatkowej zależności. |
| HTTP/JSON | `net/http`, `encoding/json` | Bez SDK LLM i rozbudowanego frameworka; kontrola deadline, body limits i redakcji. |
| SQLite | `database/sql` + `modernc.org/sqlite` | Trwałość i transakcje; driver bez CGO. |
| Java składnia | `github.com/tree-sitter/go-tree-sitter` + `github.com/tree-sitter/tree-sitter-java/bindings/go` | Parser/grammar w executable; binding wymaga CGO przy buildzie. |
| JSON Schema | `github.com/santhosh-tekuri/jsonschema/v6` | Walidacja standardowego schematu, osobna walidacja semantyczna domeny. |
| MCP | `github.com/modelcontextprotocol/go-sdk` | Oficjalny Go SDK, stdio i kontekst; real host test. |
| Git | Zewnętrzny Git CLI, `os/exec.CommandContext` | Gotowa semantyka diff/revisions; argumenty bez shell interpolation, jawna zależność instalacji. |
| Release | GoReleaser + natywna matrix CI | Packaging/checksums/SBOM, własna Formula i Scoop manifest. |

Dokładne stabilne wersje, licencje, moduły transitives i zgodność API zamraża T02 w ADR/go.mod/go.sum. Upgrade biblioteki wymaga odpowiednich testów, nie nowej decyzji o języku. [Źródła](SOURCES.md) zawierają oficjalne dokumentacje i repozytoria.

## 4. Analiza Java/Spring bez JVM
Tree-sitter dostarcza składnię i lokalizacje; nie jest kompilatorem ani kompletnym type resolverem. T14 indeksuje package/import/type/member/method/annotation/test, w tym podpis metody i dokładne source refs obu stron snapshotu. Byte offsets mapujemy do linii dla Unicode/CRLF. Nieparsowalne i niekwalifikowane konstrukcje tworzą diagnostics/unknown, bez wymyślania symbolu.

T59 buduje ograniczone lokalne resolution: package/import, właściciel, nazwa, typ i sygnatura; zachowuje kandydatów i pewność. Bezpośrednia lokalna relacja ma dowód źródłowy. Niepewne przeciążenie, reflection, Lombok/generated code, zewnętrzna hierarchia i dynamiczna konfiguracja pozostają unknown. Nie uruchamiamy Maven/Gradle ani nie pobieramy classpath. Wymaganie „bezpośrednie zależności” oznacza kwalifikowane lokalne powiązania i jawne pominięcia, nie gwarancję pełnej semantyki JVM.

T15–T17 korzystają z indeksu i resolution do adnotacji Spring, HTTP/Kafka/JPA oraz migracji SQL. Adnotacja jest faktem syntaktycznym; skuteczna transakcja, wykonana ścieżka czy zewnętrzny konsument wymagają dodatkowych dowodów. Brak resolution zwiększa gaps i konserwatywny zakres invalidation T33. T18 importuje test manifests; wykrycie testu nadal daje NOT_RUN.

Fixtures Java17/21/25 kwalifikują konkretną składnię, a preview/unsupported pozostają jawne. Parser/tree/query/cursor mają określone Close i nie są współdzielone bezpiecznie między goroutines przez domysł. Duże repo analizujemy ograniczoną pulą oraz budżetem pamięci. [Binding i lifetime](https://github.com/tree-sitter/go-tree-sitter), [Java grammar](https://github.com/tree-sitter/tree-sitter-java).

## 5. TUI — Bubble Tea v2
Kontrakt: `Init() tea.Cmd`, `Update(tea.Msg) (tea.Model, tea.Cmd)`, `View() tea.View`. View oblicza widok z modelu; Update jest jedynym właścicielem selection/focus/path/scroll. Bubble Tea nie liczy coverage ani nie zapisuje własnych decyzji poza engine.

Lip Gloss układa lewą listę i płaskie kolumny. Przy szerokim terminalu widać rodzica/bieżący/następny poziom; przy wąskim aktywną kolumnę z kontekstem. Bubbles viewport obsługuje dowody/kod, textinput wyszukiwanie, spinner postęp. Klawisze trafiają do aktywnego komponentu; domenowy drilldown i history są osobnymi stanami.

I/O i komendy silnika idą przez tea.Cmd i wracają jako tea.Msg z session/graphVersion. Odpowiedź dla starej wersji nie nadpisuje nowej. Brak sieci/DB w Update/View. Eventy resize przeliczają layout bez gubienia fokus/scroll. Prawdziwe Windows Terminal/xterm/Terminal/iTerm2 testują klawiaturę, optional mouse, Unicode/ASCII, no-color i terminal restoration. [API v2](https://pkg.go.dev/charm.land/bubbletea/v2).

## 6. OpenRouter, dane i zasoby
Consumer interface w `internal/analysis`: `Analyze(ctx context.Context, req Request) (Response, error)`. `*openrouter.Client` jest jedyną produkcyjną implementacją; fake w `_test.go`. `New(cfg, *http.Client)` waliduje konfigurację i pozwala testować z `httptest.Server`. Nie dodajemy frameworka providerów ani wyboru niezaimplementowanych adapterów.

POST Chat Completions, stream=false, model i wymagany strict JSON Schema; locally validated wynik. Timeout przez context i klienta HTTP, ograniczony response body, jawne mapowanie usage/cost/error. Deadline dociera do I/O. Retry należy tylko do T26; transport nie powtarza samodzielnie requestu. Cancel może zatrzymać lokalne oczekiwanie, nie gwarantuje anulowania kosztu dostawcy. Szczegóły wire contract i 402/429/5xx w CONTRACTS §8.

`database/sql` utrzymuje SQLite z WAL, foreign keys, busy timeout i kwalifikowaną konfiguracją. Tylko worker zapisuje; transaction obejmuje stan, wersję i command dedup. Migracje mają backup/restore. Domain payloads i transport envelopes są wersjonowane; `go:embed` włącza schemas/prompts/default assets do executable. Logi MCP trafiają stderr, stdout jest protokołem.

## 7. Jeden program i instalacja
Artefakty GA: Windows amd64 `changegraph.exe`, Linux amd64/arm64 oraz macOS amd64/arm64 `changegraph`. Archiwa ZIP/tar.gz zawierają program, licencje i instrukcję; runtime zasoby są wbudowane. Brak JDK/Go/C compiler i własnych dynamicznych DLL/.so u użytkownika. Git jest jawną zależnością analizy; offline odczyt sesji nie wymaga Git. Windows ARM64 nie jest deklarowany jako wspierany bez osobnej kwalifikacji.

Tree-sitter wymusza `CGO_ENABLED=1` podczas builda. T02/T51 używają natywnych runnerów dla OS/arch, ewentualnie osobno kwalifikowanego cross toolchain. Nie zakładamy prostego crossbuild ani pełnej statyczności. Parser/grammar są linkowane do programu; systemowe biblioteki OS są dozwolone i opisane. Linux baseline Ubuntu24.04/libc; minimalny macOS i Windows są zapisane przy buildzie. Kontrola dumpbin/ldd/otool i clean machine jest obowiązkowa. [Ograniczenia CGO w GoReleaser](https://goreleaser.com/resources/limitations/cgo/).

T60 dostarcza własny Homebrew tap z Formula obsługującą macOS oraz Linux i odpowiednie arch/SHA256; nie zastępujemy Linux kanału caskiem macOS. Windows: Scoop bucket z manifestem .exe i Git, alternatywnie ZIP. Przykładowe polecenia po ustaleniu właściciela: `brew install <owner>/tap/changegraph`, `scoop bucket add <bucket> <url>` i `scoop install <bucket>/changegraph`; placeholders nie są opublikowanym kanałem. Winget manifest jest przygotowany i sprawdzony; przyjęcie do publicznego katalogu jest zewnętrznym procesem.

Install/upgrade/uninstall na czystym OS zachowuje dane sesji. Doctor sprawdza Git, config, permissions i provider bez ujawniania klucza. Release zawiera version/commit/build metadata, checksum/SBOM/licencje i podpis stosowny do platformy. T58 ocenia konkretny build. Dokumentacja nie oznacza, że wykonano już build lub opublikowano tap/bucket.

## 8. Granulacja i kolejność
T01: jeden moduł/build; T02: kwalifikacja bibliotek/CGO; T14: składnia; T59: ograniczone lokalne referencje; T15–T19: detektory/context; T20: OpenRouter; T39–T44: TUI; T51: artefakty; T60: kanały instalacji. Pozostałe karty zachowują pełny silnik, harness, QA, recovery, migrations i odbiór.

Model otrzymuje jedną kartę, potrzebny fragment tego dokumentu oraz kontrakt konsumenta. Nie ładuje całej architektury. Wszystkie karty mają 4–12 h i jeden sprawdzalny rezultat; szerszą implementację dzielimy przed rozpoczęciem. Wersje bibliotek i hosta są wynikiem kwalifikacji; status dokumentacji pozostaje planned dla wykonania produktu.

## 9. Kontrakty wykonawcze po review
Normatywne uzupełnienie: [GO-EXECUTION](GO-EXECUTION.md). T61/T62 poprzedzają adaptery; T63 składa deterministic facts; T64/T65 dostarczają osobny proces i local API przed klientami; T66/T67 rezerwują koszt przed każdym HTTP; T68 tworzy pliki harnessu; T69 tworzy presentation.Navigate/GetEvidence przed terminalem.

## Projekt klawiatury
[KEYBINDINGS](KEYBINDINGS.md) jest jedyną normatywną mapą klawiszy i priorytetu zdarzeń. T70 tworzy registry/ActionID/InputScope/help, T40/T41 nawigację i viewport, T42 formularze/quit, T43 terminal qualification, T44 search/filter/palette. Wspólny rejestr używa Bubbles key.Binding; jeden event jest konsumowany raz.

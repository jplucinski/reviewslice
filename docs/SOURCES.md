# Źródła, rozstrzygnięcia i ograniczenia
Data odczytu: 6 października 2026.

## Rozmowy projektu „Review plarform”
| Ref | Rozmowa | Wkład do dokumentów |
|---|---|---|
| S01 | [Review Engineering Split](https://chatgpt.com/c/6abcd694-d198-83ed-b8be-30b66decab3d) | Change Graph, before/after, CGL, IR, coverage requirements i gaps, Java/Spring |
| S02 | [Projekt UI elementy](https://chatgpt.com/c/6abfdb3b-2f48-83ed-95c1-0ab2127099f6) | Silnik, View Model, wspólne komendy, TUI i agent, trwałość i aktualność |
| S03 | [Plan MVP DSL](https://chatgpt.com/c/6ac0c7d7-b438-83eb-a207-0c08a5b5bbff) | Facts → interpretation, collector, walidacja, deterministyczny renderer, feedback |
| S04 | [Opis zmiany w Review DSL](https://chatgpt.com/c/6ac11cec-7398-83eb-9119-166d08e824f1) | Dowody, affected/unaffected/unknown/not_analyzed |
| S05 | [Dopisz review coverage](https://chatgpt.com/c/6ac2bde3-63a4-83eb-bf0f-2cf0d712494e) | Jawne wymaganie trackowania tego, ile developer przejrzał |
| S06 | [Opis standardów TUI](https://chatgpt.com/c/6ac00295-3334-83eb-a3b8-e011f4e7960f) | Wybór poziomu wejścia, rodzic/bieżący/dalszy kontekst, historia i scroll |
| S07 | [Sprawdzenie ustaleń UI DSL — share](https://chatgpt.com/share/6ac4ad9d-c93c-83ed-b092-c3b68ce7583b) | Lewa lista root categories, płaskie pojawiające się kolumny, obie osie |

S01–S06 odczytano narzędziem aplikacji. S07 odczytano również w przeglądarce; większość odpowiedzi to wygenerowane obrazy, a dostępny tekst potwierdza kierunek UX. Ilustracje nie są specyfikacją szczegółów, treści ani kontraktów.

Odczyt S01 zawiera ucięty koniec wcześniejszego PRD. Nie rekonstruowano brakującej części. Nie odczytano dwóch dokumentów Notion wspomnianych w rozmowach. Lista obejmuje rozmowy odnalezione w dostępnej liście ostatnich 50 czatów, a nie gwarantowaną pełną historię projektu.

## Kolejność rozstrzygania
1. Bieżąca wiadomość użytkownika: pełny produkt, harness, role, mały kontekst, relacja value/czas.
2. Późniejsze jawne korekty użytkownika: kolumny i lewa lista, wybór poziomu, tracking.
3. Wcześniejsze koncepcje wspólnego grafu, DSL i dowodów.
4. Nowe rekomendacje oznaczone P w PRD.

Historyczny zakaz UI w MVP nie ogranicza obecnego wydania. Początkowy YAML jako DSL zastąpiono późniejszą propozycją prawdziwego CGL, pozostawiając JSON jako IR. Wczesny jeden procent coverage zastąpiono macierzą z jawnym mianownikiem. Oglądanie elementu i potwierdzona weryfikacja są mierzone oddzielnie.

## Inspiracje harnessu
Poniższe wzorce adaptujemy, nie instalujemy pakietu ani nie kopiujemy całego procesu.
- Repozytorium opisuje małe, komponowalne skille, wspólny glossary, ADR i feedback loops: [README](https://github.com/mattpocock/skills).
- Zadania jako niewielkie, sprawdzalne przekroje funkcjonalne z zależnościami: [to-tickets](https://github.com/mattpocock/skills/blob/main/skills/engineering/to-tickets/SKILL.md).
- Krótkie instrukcje bazowe i referencje ładowane po wyraźnym triggerze: [writing-for-agents](https://github.com/mattpocock/skills/blob/main/skills/productivity/writing-for-agents/SKILL.md).
- Oddzielny transfer stanu do następnego kontekstu: [handoff](https://github.com/mattpocock/skills/blob/main/skills/productivity/handoff/SKILL.md).
- Testowanie zachowania przez publiczny interfejs: [tdd](https://github.com/mattpocock/skills/blob/main/skills/engineering/tdd/SKILL.md).

## Weryfikacja historycznych kandydatów technicznych
JavaParser i Lanterna poniżej dotyczą zastąpionej propozycji Java; nie obowiązują jako wybór ani gate T02/T14. SQLite i zasady MCP nadal są aktualne. To źródła właściwości bibliotek, nie dowody spełnienia wymagań produktu:
- [JavaParser](https://github.com/javaparser/javaparser) — historyczny parser Java i analiza symboli, zastąpiony w planie Go przez Tree-sitter oraz T59.
- [Lanterna](https://github.com/mabe02/lanterna) — historyczny kandydat Java TUI; zastąpiony przez Bubble Tea v2.
- [SQLite WAL](https://www.sqlite.org/wal.html) — lokalny zapis; worker zapewnia jeden writer i lokalny dysk. Nie projektujemy współdzielonej bazy na filesystemie sieciowym.
- [MCP tools](https://modelcontextprotocol.io/specification/2025-06-18/server/tools) — kontrakt narzędzi i błędów. Wersję protokołu uzgadnia adapter podczas kwalifikacji; link nie oznacza wyboru najnowszej wersji.


## Uzupełnienie decyzji — OpenRouter
Użytkownik doprecyzował zakres: adapter LLM ma od razu jedną implementację OpenRouter. Aktualizacja obejmuje FR10, D03, T20, Q20, kontrakt i onboarding; nie jest już otwartym wyborem dostawcy.
Oficjalne źródła sprawdzone6 października2026: [API](https://openrouter.ai/docs/api_reference/overview), [Structured Outputs](https://openrouter.ai/docs/guides/features/structured-outputs), [Errors](https://openrouter.ai/docs/api_reference/errors-and-debugging). Konkretne parametry timeout/budżet i sposób kwalifikacji są decyzją naszego produktu.

## Aktualizacja technologii: Go (6 października 2026)
Wybór Go zastępuje wcześniejsze propozycje JVM/JavaParser/Lanterna. Java pozostaje językiem analizowanych repo; stare odnośniki technologiczne są historią, nie obowiązującym stackiem. Źródła sprawdzone dla aktualizacji:
- [Effective Go](https://go.dev/doc/effective_go) i [układ modułów](https://go.dev/doc/modules/layout): konwencje i jeden moduł cmd/internal.
- [Go releases](https://go.dev/doc/devel/release): wersja toolchain do przypięcia w T02, bez main/latest w release.
- [Bubble Tea](https://github.com/charmbracelet/bubbletea), [API v2](https://pkg.go.dev/charm.land/bubbletea/v2), [Lip Gloss](https://github.com/charmbracelet/lipgloss), [Bubbles](https://github.com/charmbracelet/bubbles): Elm-style model i komponenty terminala. Używamy v2 import paths, nie przykładów v1.
- [go-tree-sitter](https://github.com/tree-sitter/go-tree-sitter) i [Java grammar](https://github.com/tree-sitter/tree-sitter-java): binding CGO i zarządzanie lifetime; nie dostarczają automatycznie pełnej semantyki kompilatora.
- [modernc SQLite](https://pkg.go.dev/modernc.org/sqlite): driver database/sql bez CGO; nie usuwa CGO pochodzącego z parsera.
- [Cobra](https://github.com/spf13/cobra), [JSON Schema](https://github.com/santhosh-tekuri/jsonschema), [oficjalny MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk): biblioteki CLI, walidacji i transportu.
- [GoReleaser CGO](https://goreleaser.com/resources/limitations/cgo/): kwalifikacja natywnych buildów zamiast założenia prostego crossbuild.
- [Homebrew formula](https://docs.brew.sh/Formula-Cookbook), [Scoop manifests](https://github.com/ScoopInstaller/Scoop/wiki/App-Manifests): własne kanały instalacji i upgrade.

Przypięcie dokładnych stabilnych wersji, licencji i kwalifikacja targetów pozostają rezultatem T02. Niniejsza rewizja dokumentacji nie jest dowodem działania aplikacji ani natywnych buildów.

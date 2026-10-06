# Change Graph — Implementation Plan

> Dla wykonawców: realizuj po jednej karcie z tasks/. Wykonanie może stosować superpowers:executing-plans; subagent-driven-development tylko po wybraniu takiego sposobu pracy. Kroki kart mają checklisty i dowody zakończenia.

**Cel:** pełny lokalny produkt do semantycznego review Java/Spring, obsługiwany z TUI i agentów, z wiarygodnymi dowodami i review coverage.
**Architektura:** modularny monolit Go; osobny worker tego samego executable jest jedynym writerem. CGL → JSON IR → engine → View Model → TUI/CLI/MCP. Analizowany kod pozostaje Java/Spring.
**Tech stack:** Go, Bubble Tea v2 + Lip Gloss v2 + Bubbles, Cobra, Tree-sitter Java, database/sql + modernc SQLite, net/http OpenRouter, oficjalny Go SDK MCP. Wersje i CGO kwalifikowane w T02; [decyzje Go](GO-DESIGN.md).
**Spec:** [PRD](PRD.md), [kontrakty](CONTRACTS.md), [harness](HARNESS.md).
**Status:** szczegółowy plan do wykonania; kod produktu nie został utworzony. Dostawca pierwszego wydania jest rozstrzygnięty: port analysis.ModelClient + produkcyjny openrouter.Client; fake jest test-only.

## 1. Zasady globalne
- TUI i agent operują na tej samej sesji, tej samej polityce i tym samym snapshotcie.
- Human review wymaga jawnej ludzkiej decyzji; odwiedzenie widoku i wynik agenta są osobnymi zdarzeniami.
- Evidence PASSED wymaga manifestu uruchomienia; sama obecność testu to NOT_RUN.
- Unknown/not_analyzed/partial/stale są zachowane; żadna warstwa nie przepisuje ich na verified.
- Kod repo jest niezaufany, test execution domyślnie off; bez automatycznego merge/postowania.
- Docelowy profil małego modelu 16k: pakiet jest dzielony przed przekroczeniem budżetu.
- Każdy task ma konkretne blocker edges; do rozpoczęcia potrzebuje tylko własnej karty, wybranych FR, kontraktu i artefaktów blockerów.
- Wydanie końcowe wymaga E0–E7. Działający collector/CLI/TUI jest etapem integracyjnym, nie odbiorem całego produktu.

## 2. Struktura przyszłego repo
Jeden moduł Go (`go.mod`, `go.sum`), bez wielomodułowego odpowiednika Maven. Pakiety `internal` chronią API implementacji; nazwy są krótkie i opisują odpowiedzialność.

| Pakiet | Odpowiedzialność |
|---|---|
| cmd/changegraph | Jeden executable i composition root; cli/tui/serve/mcp |
| internal/review | Typy domeny, graf, snapshot i invarianty |
| internal/definition, internal/cgl | JSON Schema/IR/policy, parser i formatter CGL |
| internal/source, source/git, source/java | Git, Tree-sitter, lokalny indeks/ref resolution, detektory i evidence |
| internal/analysis | Context, consumer ModelClient, facts/interpretation, merge/retry |
| internal/engine | Sesje, coverage, decyzje, scheduler, recovery i consumer store |
| internal/adapters/openrouter, sqlite | net/http provider i database/sql storage |
| internal/presentation | Projekcje, czysta nawigacja i deterministyczny report |
| internal/cli, internal/tui | Cobra oraz Bubble Tea v2/Lip Gloss/Bubbles |
| internal/worker, internal/transport/localapi | Lifecycle, discovery, auth i HTTP JSON server/client |
| internal/source/pipeline | Orkiestracja deterministycznych detektorów przed context planner |
| internal/agent, internal/adapters/mcp | Semantyczne API i oficjalny Go MCP SDK |
| internal/eval, internal/harness | Evals, manifesty i walidacja pakietów |
| assets, evals, build | Wbudowane zasoby, fixtures/dataset oraz release/packaging |

Testy `_test.go` są obok odpowiedzialnego pakietu. Wydziel publiczne `pkg` dopiero dla rzeczywistego zewnętrznego konsumenta. Domena nie importuje SDK ani transportu; interface należy do konsumenta. Typowane adapter DTO są mapowane do domeny. Szczegóły: [GO-DESIGN](GO-DESIGN.md).

## 3. Etapy i definicje zakończenia
| Etap | Rezultat sprawdzalny end-to-end | Gate |
|---|---|---|
| M0: E0 i T12/T28 | Build, kontrakty, jednoznaczny snapshot, trwały zapis, dataset i harness | Zweryfikowane D01–D03, brak zależności od lokalnych dev tools |
| M1: E1 | Ręczny CGL → walidowany IR → eksport z polityką | Parser, semantyka, refs i roundtrip na fixtures |
| M2: E2–E3 | Rzeczywisty diff → facts → interpreted graph z omissions | Progi quality na validation set, ograniczony koszt i brak invented evidence |
| M3: E4 | Sesja → decyzje → coverage → nowy commit → stale → restart | Wszystkie invarianty coverage i trwałości |
| M4: E5 | Reviewer wykonuje pełny workflow terminalowy | Columns, wejście z każdej lens, keyboard-only, resize i evidence |
| M5: E6 | Ta sama sesja dostępna w agencie oraz read-only CI | Rzeczywisty host MCP, permissions i snapshot gate |
| M6: E7 | Clean install, migration, recovery, quality, security i usability | Release gate T58; to jedyne zakończenie produktu |

M0–M6 są bramkami integracji, nie ścisłymi paczkami kolejno tworzonych poziomych warstw. Po gotowych portach wykonuj weryfikowalne przekroje, np. kolekcja snapshotu→zapis→CLI, human decision→coverage→TUI, agent proposal→engine→View Model. T12 i T28 mogą zacząć wcześnie; lista blockerów jest nadrzędna wobec numeracji.

## 4. Dependency graph i kolejność
Gotowe taski to te, których wszystkie blokery są done z dowodem. Numery kart są identyfikatorami, nie nakazem wykonania rosnąco — T07 wymaga T12, T25 wymaga T28. Przykładowe zależności wykonawcze (numery nie są kolejnością):
- Source: T05 → T61 → T12/T13 → T14/T59 → T15/T16/T17/T18 → T63 → T19.
- Storage: T05/T06/T11 → T62 → T28 → T29 → T64; T34 dodaje recovery pod gotową blokadą procesu.
- Model: T20/T28 → T66, T19/T20 → T21, T66/T21 → T67 → T22/T23/T24 → T25/T26.
- UI: T30/T31/T32 → T36 → T69; T64/T34/T26/T33/T35/T36/T69 → T65 → T38/T39 → T70 → T40/T41/T42 → T45/T46/T49.
- Wydanie: T51 → T60 → T52; wszystkie karty prowadzą przez zależności do T58.

Lista blockerów i wynik producenta są nadrzędne. [GO-EXECUTION](GO-EXECUTION.md) przypisuje typy do plików, ustala lokalny protokół i politykę budżetu; [TASK-MANIFEST](TASK-MANIFEST.json) jest indeksem kart.

Wąskie gardła: kontrakty, collector source identity, coverage invariants, TUI terminal qualification i host MCP. Nie planujemy nominalnego czterokrotnego przyspieszenia przez czterech agentów.

## 5. Karty zadań
Każda karta zawiera rezultat, required context, ścieżki, port, zależności, kroki, QA case i Definition of Done. Zadanie, które przekracza 12h lub budżet kontekstu, rozbijamy na zaakceptowane subtaski zachowujące publiczne interfejsy. T08/T02/T57 mają mierzalny artefakt kwalifikacji; nie dopisujemy do nich bezwartościowych unit tests.

| Task | Rezultat | Blocked by | h |
|---|---|---|---:|
| [T01](tasks/T01.md) | Build i kontrakt pracy | — | 4–6 |
| [T02](tasks/T02.md) | Kwalifikacja technologii i ADR | T01 | 8–12 |
| [T03](tasks/T03.md) | Manifest kontekstu i walidacja uprawnień | T01 | 6–10 |
| [T04](tasks/T04.md) | Dataset i baseline wartości | T01 | 8–12 |
| [T05](tasks/T05.md) | Publiczne DTO i błędy | T01 | 6–10 |
| [T06](tasks/T06.md) | Graf IR i before/after | T05 | 6–10 |
| [T07](tasks/T07.md) | Walidacja semantyczna | T06, T12, T61, T11 | 8–12 |
| [T08](tasks/T08.md) | Gramatyka CGL i przykłady | T06 | 4–6 |
| [T09](tasks/T09.md) | Parser i kompilator CGL | T08, T11 | 8–12 |
| [T10](tasks/T10.md) | Formatter i import/export CGL | T09, T06 | 6–10 |
| [T11](tasks/T11.md) | Polityka repo i obowiązki review | T06, T08 | 6–10 |
| [T12](tasks/T12.md) | Snapshot Git i źródła | T61 | 6–10 |
| [T13](tasks/T13.md) | Nietypowe pliki i zakres zmian | T12 | 6–10 |
| [T14](tasks/T14.md) | Indeks symboli Java i testów | T12, T13, T02, T61 | 8–12 |
| [T15](tasks/T15.md) | Spring dependencies i runtime | T14, T59 | 8–12 |
| [T16](tasks/T16.md) | Kontrakty HTTP i Kafka | T14, T59 | 8–12 |
| [T17](tasks/T17.md) | Dane, JPA i migracje SQL | T14, T13, T59 | 8–12 |
| [T18](tasks/T18.md) | Dowody testowe i manifest uruchomienia | T14, T12 | 6–10 |
| [T19](tasks/T19.md) | Context planner i budżet | T63, T05 | 8–12 |
| [T20](tasks/T20.md) | Port LLM i produkcyjny adapter OpenRouter | T05, T02 | 6–10 |
| [T21](tasks/T21.md) | Secrets i granica wysyłki | T19, T20 | 6–10 |
| [T22](tasks/T22.md) | Ekstrakcja faktów | T19, T67, T07 | 6–10 |
| [T23](tasks/T23.md) | Interpretacja semantyczna | T22, T11 | 8–12 |
| [T24](tasks/T24.md) | Merge fragmentów i runtime harness | T23, T68 | 8–12 |
| [T25](tasks/T25.md) | Scheduler zadań i checkpoint | T24, T28, T66, T67 | 8–12 |
| [T26](tasks/T26.md) | Retry, repair i partial result | T25, T20 | 6–10 |
| [T27](tasks/T27.md) | Quality evaluator i wybór modelu | T04, T23, T26 | 8–12 |
| [T28](tasks/T28.md) | SQLite i atomowy zapis | T62, T02 | 8–12 |
| [T29](tasks/T29.md) | Silnik sesji i komendy | T28, T62, T12 | 8–12 |
| [T30](tasks/T30.md) | Coverage engine i gaps | T29, T11 | 8–12 |
| [T31](tasks/T31.md) | Decyzje człowieka i waiver | T29, T30 | 6–10 |
| [T32](tasks/T32.md) | Tracking i głębokość review | T29, T30 | 6–10 |
| [T33](tasks/T33.md) | Nowy commit i invalidation | T31, T24, T14, T59 | 8–12 |
| [T34](tasks/T34.md) | Recovery workera po przerwaniu | T25, T28, T29, T64 | 8–12 |
| [T35](tasks/T35.md) | Feedback i korekta grafu | T31, T24 | 6–10 |
| [T36](tasks/T36.md) | Projekcje i Review View Model | T30, T31, T32 | 8–12 |
| [T37](tasks/T37.md) | Deterministyczne raporty | T36, T10 | 6–10 |
| [T38](tasks/T38.md) | Kompletny workflow CLI | T65, T37, T35 | 8–12 |
| [T39](tasks/T39.md) | TUI: lewa lista i kolumny | T36, T65, T02 | 8–12 |
| [T40](tasks/T40.md) | Nawigacja i historia TUI | T39, T32, T69, T70 | 8–12 |
| [T41](tasks/T41.md) | Evidence viewer i before/after | T39, T69, T70 | 8–12 |
| [T42](tasks/T42.md) | Akcje review i konflikty w TUI | T40, T31, T35 | 6–10 |
| [T43](tasks/T43.md) | Terminal resize, klawiatura, mysz | T39, T40, T41 | 8–12 |
| [T44](tasks/T44.md) | Search, filtry i status analiz | T42, T25 | 6–10 |
| [T45](tasks/T45.md) | API semantyczne i tekst agentów | T36, T38, T65 | 8–12 |
| [T46](tasks/T46.md) | Serwer MCP i uprawnienia | T45, T21 | 8–12 |
| [T47](tasks/T47.md) | Graf coding agenta i verifier | T24, T07, T45 | 8–12 |
| [T48](tasks/T48.md) | Host adapter i skille użytkowe | T46, T47, T68 | 6–10 |
| [T49](tasks/T49.md) | Wspólna sesja TUI i agent | T46, T42, T34, T65 | 6–10 |
| [T50](tasks/T50.md) | CI i kontrola aktualności raportu | T37, T38, T33 | 6–10 |
| [T51](tasks/T51.md) | Pakiety na wspierane OS | T38, T43, T46, T02 | 8–12 |
| [T52](tasks/T52.md) | Onboarding i przykładowe repo | T51, T48, T50, T60 | 6–10 |
| [T53](tasks/T53.md) | Migracje, backup i restore | T28, T51, T65 | 8–12 |
| [T54](tasks/T54.md) | Diagnostyka i runbook | T34, T51, T21 | 6–10 |
| [T55](tasks/T55.md) | Regresja end-to-end i parytet UI | T44, T49, T50, T53, T27 | 8–12 |
| [T56](tasks/T56.md) | Security i performance qualification | T54, T55 | 8–12 |
| [T57](tasks/T57.md) | Odbiór jakości i użyteczności | T55, T27 | 8–12 |
| [T58](tasks/T58.md) | Release gate i utrzymanie | T56, T57, T52 | 6–10 |
| [T59](tasks/T59.md) | Lokalne powiązania symboli Java i niepewność | T14, T02 | 8–12 |
| [T60](tasks/T60.md) | Homebrew i Scoop: instalacja oraz upgrade | T51 | 6–10 |
| [T61](tasks/T61.md) | Kontrakt katalogu źródeł i faktów Go | T05 | 4–6 |
| [T62](tasks/T62.md) | Kontrakt sesji i atomowego store Go | T06, T11 | 6–10 |
| [T63](tasks/T63.md) | Integracja kolektora, detektorów i faktów | T13, T15, T16, T17, T18, T59 | 6–10 |
| [T64](tasks/T64.md) | Proces workera, discovery i uprawnienia | T29 | 8–12 |
| [T65](tasks/T65.md) | Lokalne API Go: serwer, klient i composition root | T64, T34, T26, T35, T36, T69, T33 | 8–12 |
| [T66](tasks/T66.md) | Trwały budżet kosztu i atomowe rezerwacje | T28, T20 | 8–12 |
| [T67](tasks/T67.md) | Bramka wywołań modelu: redakcja, cena i budżet | T66, T21 | 6–10 |
| [T68](tasks/T68.md) | Development skills, role i pakiet zadania Go | T03 | 6–10 |
| [T69](tasks/T69.md) | Rdzeń nawigacji i evidence w presentation | T36, T18, T12 | 6–10 |
| [T70](tasks/T70.md) | Rejestr akcji, key bindings i pomoc TUI | T39 | 4–6 |

## 6. Estymacja i stosunek wartości do czasu
Roboczogodziny oznaczają czas pracy inżynierskiej, review i task-local validation. Nie są czasem generowania tokenów. Nie oszacowano kosztu LLM w pieniądzu bez wyboru modelu i liczby analiz. Godziny z T04/T27/T55–T58 już obejmują odpowiednią kwalifikację QA; nie doliczamy jej drugi raz.

| Etap | Zakres | Roboczogodziny |
|---|---|---:|
| E0 | Fundamenty, kontrakty i harness | 42–66 h |
| E1 | IR, CGL i polityka | 38–60 h |
| E2 | Git, Java i fakty z detektorów | 72–112 h |
| E3 | Analiza LLM, bramka i budżet | 70–110 h |
| E4 | Silnik, worker, coverage i trwałość | 72–112 h |
| E5 | Local API, CLI, TUI i prezentacja | 84–130 h |
| E6 | Agenci, MCP i CI | 42–66 h |
| E7 | Gotowość produkcyjna i odbiór | 64–100 h |
| Razem | 70 kart | **484–756 h** |
| Rezerwa 20% | Integracja i poprawki po odbiorze | **97–151 h** |
| Budżet planistyczny | Pełne wydanie | **581–907 h** |

Przy 8h/dzień to 73–114 osobodni z rezerwą; około 15–23 tygodni pracy netto jednej osoby przy 40h/tydzień. Estymacja obejmuje wykonanie zadań, lecz dostępność uczestników badania, kont do podpisu i zewnętrznych kanałów może wydłużyć kalendarz. Szerokie zadanie trzeba podzielić przed startem, jeśli kwalifikacja przekroczy 12h.

Największa niepewność: kwalifikacja TUI/hosta, jakość semantyczna na trudnych zmianach i zakres analizy Java/Spring. Po M0 oraz T27 aktualizujemy widełki na podstawie evidence. Go jest zatwierdzonym kierunkiem. T59 dodaje ograniczony resolver lokalny, a T60 kanały Homebrew/Scoop; koszty są jawne. Pełna analiza kompilatora Java z classpath nie należy do tego zakresu; nierozstrzygnięte zależności dają unknown i konserwatywne gaps.

Value/czas:
- Najpierw prawidłowe source refs, validator i coverage; błędnie wiarygodny raport niszczy wartość całego UI.
- Reuse parserów, git CLI i SQLite; bez Graph DB, full-repo embeddings i microservices.
- Deterministyczny renderer ogranicza generację i zachowuje spójność surfaces.
- Specialist LLM tylko tam, gdzie polityka lub wpływ go uzasadnia; cache keyed by snapshot+context+schema+prompt+model+policy.
- Text fallback w agentach jest pełnoprawną funkcją; natywne karty nie blokują hostów bez takiej możliwości.
- 70 kart oznacza komplet implementacji, a nie uruchomienie 70 osobnych drogich agentów. Wykonawca może pracować kolejno; świeży kontekst wymieniamy, gdy wymagają tego rozmiar/rola/niezależność review.

## 7. Ryzyka i punkty rozstrzygnięcia
| Ryzyko | Sygnał | Działanie i właściciel |
|---|---|---|
| TUI library nie działa w wymaganym terminalu | T02 native terminal probe fails | Tech Lead diagnozuje backend/wersję Bubble Tea i aktualizuje ADR; zmiana biblioteki wymaga jawnego uzasadnienia |
| Tree-sitter/CGO nie spełnia dystrybucji | T02 native builds zależą od własnych DLL lub parser ma luki | Release/Source Engineer naprawia linking/kwalifikację; unsupported pozostaje jawne, brak cichego przejścia na JVM |
| Model produkuje zmyślone związki | Precision/recall poniżej celu | Harness Engineer poprawia context/prompts/detectors, ponownie eval |
| Coverage liczony po kliknięciach | Q30/Q32 fails | Engine owner poprawia invariant; release blocked |
| Nowy SHA zachowuje stare „verified” | Q33 fails | Invalidation rozszerzone konserwatywnie; nie pokazujemy green |
| Recovery dubluje wyniki | Q28/Q34 fails | Command dedup/checkpoint semantics; replay test przed UI |
| MCP host różni się capabilities | Q46/Q48 fails | Integration Engineer uzgadnia protocol i pełny fallback, aktualizuje matrix |
| Sekrety lub komendy z repo przekraczają granicę | Q21/Q56 fails | Security guard i transport isolation; release blocked |

## 8. Review Focus — obowiązkowe przypadki
1. Rename/delete/symlink i filenames z metaznakami — T13 nie czyta poza repo ani nie uruchamia shell.
2. Nowy commit zmienia dowód przez zależność pośrednią — T33 daje stale, także gdy sam target nie ma bezpośredniego diffu.
3. Partial/waived/unknown i mianownik 0 — T30 zachowuje jawny denominator, strict coverage i readiness.
4. Lost response po commit i powtórzona komenda — T29/T34 dedup, bez podwójnej decyzji.
5. Agent wysyła forged HUMAN/PASSED — T24/T46/T47 odrzuca; T18 wymaga real execution manifest.

## 9. Definition of Done tasku i produktu
Task done: publiczny wynik działa na wskazanym fixture; testy zachowania mają dowód; interfejs zgodny; nie ma sekretnych side effects; task/FR/QA mapping aktualny; handoff wskazuje snapshot, checks i następny krok. Właściciel wyjaśnia każdą pozostałą lukę.

Produkt done: wszystkie gates z PRD §12 i QA-PLAN §8 przechodzą na tym samym buildzie. Żadne częściowe milestone nie zastępuje T58. Dostarczony obecnie pakiet jest dokumentacją do wykonania, nie dowodem przetestowania przyszłego programu.

## 10. Korekta wykonawcza po review
Karty T61–T69 dostarczają brakujące fundamenty: source contracts, engine/store contracts, integrację detektorów, lifecycle workera, lokalne API, trwałe rezerwacje kosztu, bramkę modelu, development skills oraz presentation primitives. Istniejące karty mają poprawione scope i zależności; UI konsumuje gotowe porty Go.

Nowy zakres dodaje 58–92 h względem wcześniejszego planu Go. Suma 484–756 h jest estymacją przed implementacją, nie obietnicą terminu. Kwalifikacja T02 i T59 oraz odbiór QA aktualizują widełki na podstawie wyników. Review findings i ich pokrycie: [REVIEW-RESOLUTION](REVIEW-RESOLUTION.md).

## 11. Projekt klawiatury
[KEYBINDINGS](KEYBINDINGS.md) zamyka mapę dla każdego kontekstu, konflikt tekst/skróty, help/paletę, forms/confirm/quit i przenośny fallback. T70 (4–6h) dostarcza rejestr przed T40/T41; T42–T44 implementują opisane zachowania. QA KB01–KB11 jest obowiązkowe w T55/T58.

## 12. Mały kontekst i przepływ artefaktów
Każda karta ma [pakiet startowy](contexts/index.json), selektory detali oraz format exports. [CONTEXT-AUDIT](CONTEXT-AUDIT.md) ocenia wszystkie70 kart. [DATA-FLOW](DATA-FLOW.md) i context-flow.json rozdzielają kontrakty od evidence gates. Szersze zadania używają etapów z checkpointami, zachowując dotychczasowe godziny i końcowy gate. Zakończony blocker nie oznacza wczytania jego całego kodu.

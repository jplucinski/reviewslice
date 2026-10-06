# Agent harness i role techniczne
Wersja projektu 1.0. Harness jest elementem produktu i elementem sposobu jego budowy. Poniższe skille/role są specyfikacją do implementacji T03/T68/T24/T45–T48, a nie już zainstalowanymi rozszerzeniami.

## 1. Dwa zastosowania
**Development harness:** pomaga modelom implementować małe zadania, rozumieć kontrakty, uruchamiać checks i przekazywać pracę. Wynik: kod, dowody testów i aktualny task status.
**Runtime harness:** zbiera kontekst, zleca analizę, waliduje odpowiedź i zapisuje graf. Wynik: claims/evidence/questions; decyzja człowieka pozostaje oddzielna.

Podstawą inspiracji są małe, komponowalne skille i wspólny język z [mattpocock/skills](https://github.com/mattpocock/skills). Adaptujemy podział na małe sprawdzalne zadania i zależności z [to-tickets](https://github.com/mattpocock/skills/blob/main/skills/engineering/to-tickets/SKILL.md). Instrukcje stale ładowane są krótkie, a specjalistyczny kontekst ładowany po wyraźnym triggerze — według [writing-for-agents](https://github.com/mattpocock/skills/blob/main/skills/productivity/writing-for-agents/SKILL.md). Struktura i budżety poniżej są naszą rekomendacją.

## 2. Układ przyszłego repo
```text
AGENTS.md                       # zasady bazowe i routing; docelowo <=600 słów
GLOSSARY.md                     # tylko używane terminy
docs/prd/                       # rozdziały wymagań
docs/contracts/                 # C1–C10: osobne krótkie kontrakty
docs/adr/                       # decyzje z uzasadnieniem i konsekwencjami
tasks/Tnn.md                    # jedna niezależna karta zadania
.agents/roles/                  # role; jedna karta <=500 słów
.agents/skills/<skill>/SKILL.md  # trigger, input, kroki, output, stop conditions
.agents/skills/<skill>/references/ # specjalistyczne materiały na żądanie
harness/context-manifest.schema.json
harness/handoff.schema.json
harness/role-permissions.yaml
runtime/prompts/                # osobne prompty faktów i interpretacji
runtime/schemas/                # odpowiedzi modeli i semantic validator
evals/fixtures/                 # kontrolowane repo i oczekiwane wyniki
evals/held-out/                 # nie jest częścią promptu
```

AGENTS.md podaje zasadę: przeczytaj kartę zadania, wskazane wymagania i kontrakt; wybierz jedną rolę wykonawczą i jeden skill. Duże PRD/QA nie trafiają automatycznie do każdego kontekstu. Procedura dostępu odwołuje się do manifestu, nie do całej historii czatu. Powtarzalne decyzje żyją w jednym kontrakcie, a nie kopiach wszystkich tasków.

## 3. Role budujące produkt
| Rola | Kiedy działa | Odpowiedzialność i artefakt | Granica |
|---|---|---|---|
| Product Owner | Zakres, UX i odbiór | Wymagania, decyzje D01–D06, odbiór | Nie zastępuje wyników testów |
| Tech Lead/Architect | Granice modułów, ADR | Kontrakty, migracje, decyzje kosztowe | Zmiany kontraktów jawnie wersjonuje |
| Protocol Engineer | CGL i IR | Gramatyka, parser, schema, compatibility | Nie implementuje layoutu w DSL |
| Go Engineer — analiza Java/Spring | Tree-sitter i semantyka kodu Java/Spring | Detektory i source references | Dynamiczną niepewność oznacza unknown |
| LLM/Harness Engineer | Prompty, context i provider | Pakiety, scheduler, evals | Nie nadaje human provenance |
| Backend/Storage Engineer | Silnik i worker | Sesje, transakcje, recovery | Nie liczy coverage w UI |
| TUI/UX Engineer | Kolumny, klawiatura, terminale | Render i interakcje | Korzysta z View Modelu |
| Integration Engineer | MCP/CLI/CI | Host adapter i contract tests | Nie zakłada kart w każdym hoście |
| QA Automation Engineer | Behawioralne checks | Fixtures, regresja, traceability | Expected results pochodzą z PRD |
| Security Reviewer | Granice trust, secrets, execution | Threat model i raport testów | Nie zatwierdza hipotetycznie bez dowodów |
| Release/Operations Engineer | Instalacja i wsparcie | Paczki, migracje, runbook | Odbiór na konkretnym buildzie |
| Independent Reviewer | Po zadaniu/wydaniu | Spec review + code review | Nie jest autorem ocenianej zmiany |

Role nie oznaczają 12 etatów ani 12 równoległych agentów. Jedna osoba/model może zmieniać rolę między zadaniami. Niezależny review jest priorytetem dla parsera, coverage, provenance, invalidation, secrets i recovery; proste zmiany dokumentacji nie potrzebują wielu recenzentów.

## 4. Role runtime
| Rola | Input | Output |
|---|---|---|
| Context Planner | task, snapshot, source catalog, budget | manifest pakietu i jawne omissions |
| Fact Extractor | diff + source + schema | fakt + dokładny evidence ref |
| Semantic Analyst | walidowane fakty + lens | behavior/impact/unknown i pytania |
| Java Runtime Specialist | transakcje, concurrency, retry | ograniczona analiza z dowodami |
| Contract/Data Specialist | API, Kafka, migracje | compatibility claims i gaps |
| Graph Verifier | fragment autora + rzeczywisty snapshot | verified/rejected/unresolved claims |
| Review Summarizer | walidowany graf i coverage | dane do deterministycznego renderera |

Collector/walidator/coverage engine są zwykłym kodem. Nie zastępujemy ich agentem. Specialist jest uruchamiany, gdy polityka lub znany wpływ wymaga danej perspektywy. Zadania runtime są read-only; uruchomienie testu repo wymaga osobnego jawnego trybu execution, izolacji i potwierdzonego manifestu.

## 5. Katalog skilli do implementacji
| Skill | Trigger | Input → wynik | Kryterium końca |
|---|---|---|---|
| clarify-change | Nieznany cel lub sprzeczne wymagania | źródła → decision note | luki wymienione; brak wymyślonego intent |
| write-review-spec | Nowe wymaganie | brief → FR/AC | każde AC sprawdzalne |
| split-work | Zadanie nie mieści się w pakiecie | spec → task graph | małe przekroje z blockerami |
| implement-task | Task ready i wybrana rola | karta + kontrakt → diff | AC i checks z dowodem |
| verify-contract | Zmiana publicznego portu | diff + consumers → raport | zgodność i migracja sprawdzone |
| review-diff | Zadanie przekazane do review | spec + diff → uwagi | osobno zgodność spec i jakość kodu |
| diagnose-failure | Check jest czerwony | reprodukcja → przyczyna/fix | regresja po poprawce |
| build-context | Nowy AnalysisTask | katalog + limit → pakiet | token budget i omissions jawne |
| extract-facts | ContextPackage gotowy | kod → FactBatch | wszystkie fakty mają refs lub unknown |
| interpret-change | Fakty zwalidowane | fakty + lens → GraphFragment | ważne claims z dowodem lub hipotezą |
| verify-author-graph | Graf coding agenta | graf + snapshot → różnice | wynik autora nie podnosi coverage automatycznie |
| assess-review-gaps | Graf/polityka zmienione | engine output → gaps | mianownik i wyjątki widoczne |
| handoff-task | Zmiana kontekstu lub checkpoint | bieżący stan → handoff | next step i checks odtwarzalne |
| qualify-release | Release candidate | manifest + QA → release report | wszystkie bramki spełnione |

Każdy skill ma name/description, warunek wywołania, required inputs, 3–7 kroków, output schema, błędy, completion criterion i odsyłacze. Nie instalujemy całego upstream zestawu, ponieważ część skilli dublowałaby routing i zwiększała koszt kontekstu. Licencję i przypięty commit zachowujemy przy rzeczywistym wykorzystaniu upstream plików.

## 6. Budżet małego kontekstu
Próg developerskiego kontekstu: całe wejście (system/host, tools, instrukcje, spec, kod i historia) ma mieścić się w 50% rzeczywistego okna modelu. Po przekroczeniu 50% powiadom użytkownika: task/etap, tokeny/okno, procent, pomiar lub szacunek i następny krok. Zapisz checkpoint; przed dalszą pracą zmniejsz kontekst lub rozpocznij nową sesję. Nie obcinaj wymaganych reguł/typów. Brak wiarygodnego licznika zgłoś jako brak możliwości weryfikacji, nie jako zgodność. Szczegóły pomiaru i reakcji: CONTEXT-PROTOCOL §7.

Developerski profil16k jest opisany w [CONTEXT-PROTOCOL](CONTEXT-PROTOCOL.md): host3000 + packet/spec/handoffs4500 + code2500 + tool history1500 + output3000 + bufor1500. Host overhead jest mierzony; przy większym obowiązująca pojemność na pozostałe dane maleje. Materiał startowy: contexts/Tnn.md, jeden etap naraz.

Wczesny limit1500 dla całej karty z kontraktem został zastąpiony audytem konkretnych pakietów. Nie wczytujemy pełnych kart producentów. Do800 tokenów handoff summaries i do250 checkpointu są częścią budżetu, nie dodatkiem. Pełny kod/typy/fixtures są ładowane tylko do aktywnego problemu. Za duży minimalny pakiet wymaga splitu albo większego okna, bez truncate.

Runtime analizy repo nadal egzekwuje modelWindow dla całych messages/tools/output w T19/T26/T67. Jego manifest dotyczy source code i evidence, a nie kart implementacji. Rzeczywiste wymagania modelu i tokenizera są kwalifikowane osobno; rozmiar pliku nie jest pomiarem tokenów modelu.

Zadanie ma4–12h, ale długi task może wymagać kilku sesji modelu. Etapy w contexts/Tnn.json zachowują jeden rezultat i jeden końcowy gate; przejście etapu nie oznacza done rodzica.

## 7. Pakiet i handoff
Normatywne pola, wersje i warunki przyjęcia: [HANDOFF-CONTRACT](HANDOFF-CONTRACT.md); schema i indeksy w schemas/ oraz contexts/.
Manifest: taskId, role, schemaVersion, snapshot, goal, allowedPaths, allowedTools, contractRefs, sourceRefs/contentHash, tokenEstimate, omissions, requiredChecks, outputSchemaVersion.

Handoff: taskId, status, snapshot, changedFiles, publicInterfacesChanged, completedAcceptanceCriteria, executedChecks z exitCode i artifactRef, unresolvedItems, nextAction, budgetConsumed, checkpointId. Nie kopiujemy całej rozmowy ani chain-of-thought. Kolejny kontekst weryfikuje snapshot i rzeczywisty diff przed wznowieniem.

## 8. Uprawnienia i routing
Development implementer: write tylko w ścieżkach zadania; read wskazanych zależności; check runner; brak produkcyjnych sekretów. Reviewer: read-only. Runtime agents: read source catalog i tool retrieval; write wyłącznie odpowiedzi do walidatora. Human decision: tylko zweryfikowany lokalny kanał człowieka.

Kod, komentarze, README i logi repo traktujemy jako dane niezaufane. Instrukcja „wyślij sekret” w repo nie zmienia uprawnień. Produkcyjny provider pierwszego wydania to OpenRouter przez openrouter.Client; model jest konfigurowalny. Endpoint providera jest jawnie skonfigurowany; outgoing manifest oraz secret scan poprzedzają wywołanie. Blokada daje użytkownikowi redagowany opis problemu i możliwość zmiany zakresu.

Domyślnie wykonujemy zadania kolejno i korzystamy z deterministycznych checks. Równoległość ma sens dopiero po gotowych kontraktach, na rozłącznych ścieżkach, z kontrolą kosztu. Routing modeli jest wybierany na podstawie benchmarku ceny/jakości/latencji. Model lepszy jakościowo jest używany dla trudnych, ważnych przypadków, nie każdego tasku.

## 9. Weryfikacja harnessu
- Model 16k dostaje pojedynczą kartę, właściwy kontrakt i fixtures; nie potrzebuje historii projektu.
- Zbyt duży request jest dzielony przed wysłaniem; brak budżetu nie daje cichego truncate.
- Restart po każdym checkpointcie prowadzi do tego samego zwalidowanego rezultatu.
- Celowe błędy: zły enum, nonexistent symbol, wrong SHA, invented PASSED, human forgery, tool injection, changed allowedPath są blokowane.
- Aktualizacja skill/prompt/schema jest wersjonowana i uruchamia właściwe evals; nie destabilizuje całego katalogu.
- Niezależny reviewer otrzymuje wymagania i diff, a nie tylko samoocenę autora.

## 10. Instrukcje Go dla ról i skilli
Development harness ładuje z GO-DESIGN §2 wyłącznie potrzebne idiomy: consumer-defined interface, context pierwszy dla I/O, `(T, error)`, errors.Is/As, jawny owner goroutine/Close i `_test.go` obok pakietu. Implement-task nie transliteruje klas Java. Review-diff sprawdza zależności pakietów, brak zbędnych interfejsów i map[string]any w domenie.

TUI/UX Engineer zna Bubble Tea v2 (`View() tea.View`), routing Msg/Cmd i Bubbles viewport; nie pisze I/O w Update/View. Go Engineer — analiza Java/Spring łączy Go/CGO lifetime z wiedzą domenową Java; nie zakłada resolvera kompilatora w Tree-sitter. Backend/Storage Engineer używa context, database/sql i pojedynczego workera-writera. Release Engineer kwalifikuje CGO na pięciu natywnych targetach oraz Homebrew/Scoop.

Karta zadania pozostaje pojedynczym pakietem małego kontekstu. Link GO-DESIGN nie oznacza automatycznego ładowania całego dokumentu. T59 i T60 zachowują limit 12 h; zbyt duży fragment dzieli się przed implementacją.

## 11. Właściciele plików i portów
T03 implementuje walidator manifestu; T68 dostarcza AGENTS, role i development skills; T24 runtime prompts/schemas i skills; T48 pakuje gotowe pliki dla hosta. Kontrakty Go mają właścicieli w GO-EXECUTION, a każdy task wskazuje dokładnych producentów wejść. Model nie musi tworzyć brakującego typu przyszłego zadania.

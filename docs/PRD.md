# Change Graph — PRD pełnego produktu
Wersja 1.0 projektu dokumentu • 6 października 2026 • język: polski

## 1. Status i źródła decyzji
Dokument konsoliduje siedem dostępnych rozmów projektu „Review plarform”, w tym rozmowę z udostępnionego linku. Lista i ograniczenia odczytu: [SOURCES.md](SOURCES.md). Wymagania wynikające z bieżącej wiadomości użytkownika mają pierwszeństwo przed wcześniejszymi ograniczeniami MVP.

Oznaczenia: **U** — wymaganie użytkownika lub wyraźnie zaakceptowany kierunek rozmowy; **S** — synteza wcześniejszych propozycji; **P** — nowa rekomendacja planistyczna, wymagająca potwierdzenia przed implementacją. „Gotowy produkt” oznacza kompletną wersję do codziennego użycia w opisanym segmencie, z instalacją, wznowieniem, diagnostyką, bezpieczeństwem i utrzymaniem. Etapy pośrednie nie są zakończeniem projektu.

Nie odczytano dokumentów Notion wskazanych w dawnych rozmowach. Fragment historycznego PRD w „Review Engineering Split” został ucięty przez interfejs odczytu. Dlatego dokument nie deklaruje odtworzenia wszystkich materiałów projektu.

## 2. Problem i wartość
Kod wytwarzany przez agentów rośnie szybciej niż zdolność człowieka do jego oceny. Reviewer musi odtworzyć znaczenie zmiany z plików i diffów: zachowanie, zależności, kontrakty, stan, transakcje oraz dowody poprawności.

Produkt odwraca kolejność pracy: cel → zmiana semantyczna → wpływ → wymagane review → dowody → implementacja → kod. Reviewer zaczyna z wybranej perspektywy, zachowuje kontekst podczas zagłębiania i widzi, czego jeszcze nie zweryfikowano. Ryzyka są częścią obrazu zmiany, a nie jedyną osią produktu.

**Użytkownik główny (S):** senior backend developer oceniający zmiany Java/Spring, także wygenerowane przez agentów. **Użytkownicy dodatkowi (P):** autor zmiany, tech lead oceniający architekturę, QA sprawdzający dowody oraz agent przygotowujący graf. Role te mogą należeć do jednej osoby.

## 3. Rezultat i miary sukcesu
Po review człowiek potrafi wyjaśnić: co i dlaczego zmieniono; zachowanie przed/po; wpływ na architekturę, dane, kontrakty i runtime; dowody; luki; miejsca wymagające przeczytania kodu. Produkt nie obiecuje poprawności na podstawie samego grafu.

Proponowane cele odbioru **P**, do skalibrowania w T04/T57:
- Mediana czasu poprawnego wyjaśnienia zmiany spada o co najmniej 25% względem tradycyjnego diffu, przy poprawności odpowiedzi nie niższej niż baseline.
- Na oznaczonym zbiorze odbiorowym precyzja twierdzeń semantycznych ≥95%; recall ważnych wpływów ≥85%; szczegółowa metodologia w QA.
- Wszystkie dowody zaakceptowane jako aktualne mają prawidłowe referencje do snapshotu; test „passed” pochodzi z rzeczywistego, powiązanego wyniku uruchomienia.
- Wszystkie wymagane zadania review mają jawny status, autora, wersję kodu oraz mianownik coverage.
- Cały podstawowy workflow działa z terminala i z przetestowanego hosta agenta poprzez MCP lub pełny wariant tekstowy.

Koszt rozumienia zmiany jest główną miarą. Liczba znalezionych błędów, czas generacji, koszt analizy i liczba fałszywych alarmów są miarami pomocniczymi. Brak obowiązkowej telemetrii do dostawcy produktu.

## 4. Zakres wersji produkcyjnej
**U:** graf semantyczny; CGL; prompt contract; dowody; review coverage; trackowanie pracy człowieka; TUI; UI w agentach; wybór poziomu wejścia; kontekst przed/po podczas drill-down; lewa lista root categories; płaskie kolumny; nawigacja w obu osiach; małe zadania dla modeli z mniejszym kontekstem; techniczne role.

**S/P — zalecany zamknięty zakres wydania:** lokalna aplikacja dla jednego repozytorium na sesję; Java/Spring z analizą SQL, konfiguracji, HTTP i Kafka; Git; CLI, trwały lokalny worker, TUI, API semantyczne, serwer MCP stdio; eksport JSON/CGL/Markdown; harness tworzenia i weryfikacji grafu; CI z kontrolą aktualności artefaktu.

Gotowość obejmuje również wersjonowanie schematu, migracje danych, recovery, koszt i limity LLM, instalatory, dokumentację, regresję, dostępność podstawowych czynności z klawiatury oraz publikowalny pakiet.

**Poza zakresem proponowanego wydania P:** wielodzierżawny SaaS, rozliczenia, wielorepozytoryjny graf organizacji, pełny RAG repozytorium, autonomiczne poprawianie kodu, automatyczny merge/approve PR, rankingi developerów, osobne rozszerzenia dla każdego IDE. To granica produktu, nie wycięcie jego podstawowego workflow. MCP i adapter tekstowy zapewniają integrację agentów; natywne karty tylko tam, gdzie udokumentowany host je obsługuje.

## 5. Scenariusze użytkownika
1. Reviewer wskazuje repo i zakres Git. System zapisuje konkretne SHA, zbiera kod oraz metadane, pokazuje zakres i plan kosztu. Analiza produkuje walidowany graf, a brak kontekstu jest widoczny.
2. Reviewer wybiera „Architektura” zamiast „Cel”. Po lewej widzi kategorie i listę elementów. Prawo/Enter otwiera następny poziom w kolejnej kolumnie. Kod znajduje się na końcu wybranej ścieżki.
3. Reviewer przełącza się na „Zachowanie”. Ten sam węzeł może pojawić się w nowej projekcji, ale zachowuje tożsamość, dowody i decyzje.
4. Reviewer otwiera dowód, zaznacza element jako przejrzany albo zapisuje świadomą decyzję z uzasadnieniem. System oddziela wyświetlenie, analizę agenta, ludzkie review i weryfikację dowodami.
5. Nowy commit zmienia metodę i test. Powiązane ustalenia stają się nieaktualne; nieprzypisane lub niepewne zależności rozszerzają zakres ponownego review.
6. Użytkownik zamyka TUI podczas analizy. Worker kontynuuje lub po restarcie wraca z checkpointu. Ponowne otwarcie przywraca sesję, fokus i przewinięcie.
7. Agent przedstawia tę samą sesję tekstowo lub w kartach i proponuje analizę. Wynik agenta nie jest zapisywany jako decyzja człowieka.
8. Reviewer eksportuje raport z lukami i zaakceptowanymi ryzykami. CI sprawdza zgodność snapshotu oraz lokalną politykę; o merge decyduje istniejący proces zespołu.

## 6. Wymagania funkcjonalne
Każdy FR ma zadania i przypadki QA w [TRACEABILITY.md](TRACEABILITY.md).

| ID | Wymaganie i kryterium akceptacji | Źródło |
|---|---|---|
| FR01 | Sesja wiąże repo, base SHA, head SHA oraz opcjonalny hash dirty snapshotu. Zmiana branch nie zmienia dowodów zapisanej sesji. | S |
| FR02 | Kanoniczny, typowany graf obejmuje change, intent, behavior, invariant, architecture, data, contract, integration, runtime, implementation, evidence, risk, question i decision. Relacje mają istniejące końce. | U/S |
| FR03 | CGL jest językiem semantycznego authoringu; parser/kompilator tworzy ten sam IR co import JSON. Formatter zachowuje znaczenie. Język nie wykonuje kodu. | U/S |
| FR04 | Walidator sprawdza składnię, schemat, typy relacji, referencje, snapshot, źródła i required dimensions. Wadliwy wynik nie zostaje aktywnym grafem. | S |
| FR05 | Istotne twierdzenia mają dowód lub status hipotezy/unknown. Intent bez task/spec jest oznaczony jako nieustalony. Before/after wskazuje oddzielne strony snapshotu. | S |
| FR06 | Assessment osobno opisuje affected/unaffected/unknown/not_analyzed. Brak węzła nie oznacza unaffected; deklaracja unaffected wymaga analizy. | S |
| FR07 | Collector obsługuje pełne symbole, powiązane testy i bezpośrednie zależności; wskazuje pominięcia, nieparsowalne pliki i obcięty kontekst. | S |
| FR08 | Detektory Java/Spring identyfikują bean dependencies, public API, transakcje, async/retry, JPA, migracje i Kafka. Granice inferencji są jawne, dynamiczne zachowanie pozostaje unknown. | S/P |
| FR09 | Pipeline oddziela ekstrakcję faktów od interpretacji. Import grafu autora podlega niezależnej weryfikacji referencji i krytycznych twierdzeń. | S |
| FR10 | Port analysis.ModelClient ma od pierwszego wydania produkcyjną implementację openrouter.Client, domyślnie używaną przez worker. Klucz API, model, limity tokenów/kosztu/czasu i bounded retry są konfigurowalne. Offline pozwala przeglądać wcześniejszy wynik. testowy ModelClient jest wyłącznie testowy. | U/P |
| FR11 | Polityka repo definiuje wymagania analizy, człowieka, kompatybilności i dowodów. Nieznane wymiary i nierozstrzygnięte wyłączenia są luką. | S |
| FR12 | Review coverage pokazuje macierz wymiar × typ weryfikacji, licznik/mianownik, high-risk subset, wymagane głębokości oraz review gaps. Otworzenie elementu nie zalicza review. | U/S |
| FR13 | Tracking rejestruje visited, jawne reviewed, głębokość, autora i snapshot. Zdarzenia nawigacji służą osobnej metryce „obejrzane”, nie udają potwierdzonego zrozumienia. | U/P |
| FR14 | Decyzje człowieka, agenta i wyniki narzędzi mają osobne autorstwo. Waiver wymaga powodu; zaakceptowane ryzyko pozostaje widoczne. Konflikt wersji nie nadpisuje decyzji. | S/P |
| FR15 | Aktualizacja snapshotu unieważnia zależne dowody i decyzje; historia poprzedniej wersji jest czytelna. Przy niepewnej zależności zakres invalidation jest konserwatywny. | S |
| FR16 | TUI ma lewą listę root categories, pojawiające się płaskie kolumny i drill-down do kodu. Up/Down wybiera element, Right/Enter schodzi, Left wraca. | U |
| FR17 | Można zacząć od celu, zachowania, architektury, implementacji lub dowodów. Widoczne są rodzic, bieżący element i następny poziom. Historia jest oddzielna od ścieżki grafu. | U |
| FR18 | Wąski terminal pokazuje aktywną kolumnę i kontekst, szeroki kilka. Resize, filtry i powrót zachowują fokus/selection/scroll. Cykle grafu nie tworzą nieskończonej ścieżki. | U/S |
| FR19 | Viewer obsługuje before/after, diff, dowody, testy i otwarte pytania. Odróżnia test istniejący, uruchomiony, failed i nieaktualny. | S |
| FR20 | TUI, CLI i agent używają wspólnego View Modelu oraz komend silnika. Coverage przelicza wyłącznie silnik. | U/S |
| FR21 | Agent dostaje stronicowane semantyczne API; adapter tekstowy zawiera komplet informacji i akcji. Test na rzeczywistym hoście potwierdza obsługę MCP; brak kart jest jawny. | U/P |
| FR22 | Sesje, zadania, feedback i decyzje są trwałe. Restart nie gubi potwierdzonego zapisu ani nie powtarza skutków komendy. | S/P |
| FR23 | Eksport CGL/JSON/Markdown jest deterministyczny dla tego samego snapshotu, grafu i polityki. CI wykrywa artefakt dla innego SHA. | S/P |
| FR24 | Harness ma skille, routing ról, pakiety kontekstu, checkpointy, walidację i testy zgodności. Model o małym kontekście może wykonać pojedyncze zadanie bez całej rozmowy. | U |
| FR25 | Instalacja, onboarding, aktualizacja, backup/restore i diagnostyka działają na wspieranych OS. Błędy mają opis, kod oraz następną możliwą czynność. | P |
| FR26 | Bezpieczeństwo chroni sekrety, granice plików i komendy; kod repo jest danymi, nie instrukcją. Analiza domyślnie nie uruchamia kodu repozytorium. | P |

## 7. Review coverage — semantyka obowiązkowa
Podstawową jednostką mianownika jest **ReviewRequirement**, identyfikowane przez snapshot, policy version, targetId, dimension i checkType. Mianownik powstaje z polityki i zidentyfikowanych obszarów wpływu. Dedup po stabilnym ID zapobiega podwójnemu liczeniu w różnych projekcjach.

Stan obowiązku: missing / partial / satisfied / stale / waived. Oddzielnie trzymamy applicable / not_applicable / unknown oraz assessment wpływu. Not applicable wymaga uzasadnienia i właściwego autorstwa. Unknown pozostaje w mianowniku i blokuje gotowość, jeżeli wymóg jest obowiązkowy.

Coverage = satisfied / applicable_required. Waived jest raportowane osobno i nie podnosi strict coverage. Procent dla mianownika 0 ma wartość „nie dotyczy”, nigdy automatyczne 100%. Dodatkowo readiness uwzględnia autoryzowane waiver; wskazuje liczbę wyjątków. Mianownik i jego zmiany są widoczne, nie ma cichego podnoszenia wyniku przez usuwanie wymagań.

Przykład: 12 obowiązków, 7 satisfied, 2 partial, 1 missing, 1 stale, 1 waived: strict coverage 7/12 = 58,3%. Readiness nadal wymaga rozstrzygnięcia partial/missing/stale. Nawigacja „obejrzano 9 elementów” jest osobną informacją.

Zaliczenie human_review wymaga jawnej czynności człowieka na aktualnym snapshotcie. Metryka nie dowodzi zrozumienia ani jakości reviewera. Nie tworzymy rankingu pracowników. Test coverage mierzy wykonanie kodu; review coverage mierzy zrealizowane obowiązki review.

## 8. UX i treść
Root categories po lewej: Cel, Zachowanie, Architektura, Dane, Kontrakty, Runtime, Implementacja, Dowody, Ryzyka/Pytania, Coverage. Puste kategorie pokazują assessment i powód; nie znikają automatycznie.

Normatywna mapa: [KEYBINDINGS](KEYBINDINGS.md). Strzałki na liście nawigują, a w kodzie przewijają tekst. Tab/Shift+Tab zmienia fokus; `:` otwiera paletę, `?` pomoc, `/` search, `[`/`]` historię (Alt+strzałki są aliasem). W polach tekstowych znaki pozostają tekstem. Review wymaga formularza i jawnej aktywacji Zapisz; Esc/Ctrl+C chronią niezapisaną treść. Cały workflow ma fallback klawiaturowy bez Alt i myszy.

Dowody są dostępne ze wszystkich perspektyw. Wspólny węzeł występuje w wielu projekcjach bez duplikowania statusu. Przy cyklu pokazujemy odnośnik do znanego węzła i możliwość skoku. Kolor wspiera etykietę; tryb ASCII/monochrome zachowuje znaczenie. Motyw neonowy z ilustracji jest inspiracją estetyczną, nie wymaganiem protokołu.

## 9. Wymagania niefunkcjonalne P
Profil testowy: 4 vCPU, 8 GB RAM, SSD, repo 100 tys. plików, zmiana 200 plików/10 tys. linii, graf 10 tys. węzłów/30 tys. krawędzi; jednostki i konfigurację zapisujemy w raporcie.
- NFR01: lokalny odczyt strony 100 węzłów p95 ≤200 ms; reakcja TUI na klawisz p95 ≤100 ms; brak blokowania event loop przez LLM.
- NFR02: pakiet analizy i retrieval mieszczą się w budżecie przy modelu 16k; żadna wiadomość nie przekracza zadeklarowanego limitu. Większa zmiana jest dzielona; częściowy wynik ma jawny status.
- NFR03: zużycie pamięci procesu ≤1 GB w profilu; czas collect bez pobierania sieciowego p95 ≤30 s. Czas LLM mierzony oddzielnie zależy od modelu i sieci.
- NFR04: potwierdzony zapis jest trwały; atomowe mutacje, optimistic locking, command dedup, migracje z backupem i test restore.
- NFR05: Windows 11 + Windows Terminal/PowerShell, Ubuntu 24.04 + xterm, macOS + Terminal/iTerm2; obowiązkowe testy właściwych wersji przed wydaniem.
- NFR06: brak sekretów w logach i standardowych eksportach; outgoing manifest i allowlist katalogów; domyślne test execution off.
- NFR07: jeden wspólny kontrakt komend; kompatybilność patch/minor według jawnej macierzy, jawna odmowa nieobsługiwanej major version.
- NFR08: jeden executable bez runtime Go/JDK i własnych DLL; Git wymagany do kolekcji. Pięć artefaktów Windows amd64/Linux amd64+arm64/macOS amd64+arm64, powtarzalny build, SBOM/checksums/licencje, Homebrew tap i Scoop z clean install/upgrade/uninstall, runbook i offline review.

## 10. Architektura i wybory kosztowe P
Rozstrzygnięcie użytkownika: idiomatyczne Go i jeden executable `changegraph` (`changegraph.exe` na Windows), uruchamiany w trybie CLI/TUI/worker/MCP. Worker jest osobnym procesem tego samego programu i jedynym writerem SQLite; interfejsy korzystają z tego samego silnika. Analizowane repo pozostają Java/Spring, bez potrzeby JDK do samej analizy.

TUI: Bubble Tea v2, Lip Gloss v2 oraz Bubbles. CLI: Cobra. OpenRouter: standardowe net/http + encoding/json, jedna produkcyjna implementacja consumer interface analysis.ModelClient. SQLite: database/sql + modernc.org/sqlite. MCP: oficjalny Go SDK. Java: Tree-sitter do składni i własny ograniczony indeks lokalnych symboli/powiązań; nie pełny kompilator. Biblioteki, idiomy, CGO i instalacja są określone w [GO-DESIGN](GO-DESIGN.md).

Tree-sitter korzysta z CGO podczas budowy. Parser i grammar są włączone do executable; użytkownik nie instaluje Go/JDK/C compiler ani własnych DLL. Natywne buildy i kontrola bibliotek OS są częścią GA. Git CLI jest jawną zależnością zbierania zmian. Homebrew tap obejmuje Linux/macOS, Scoop Windows; ZIP/tar.gz umożliwia instalację ręczną. Manifest Winget jest przygotowany, przyjęcie do zewnętrznego katalogu jest osobnym procesem.

Najlepszy stosunek wartości do czasu daje jeden moduł Go i gotowe biblioteki TUI, HTTP, SQLite/MCP; nie tworzymy frameworka adapterów ani wspólnego worka interfejsów. CGL ma mały zamknięty parser, bez makr/pętli/executable imports. Deterministyczne fakty i walidacja ograniczają wywołania LLM. Nierozstrzygnięte typy, reflection i zewnętrzne zależności pozostają unknown z jawną konsekwencją dla review.

## 11. Decyzje przed implementacją
Plan zawiera domyślne rekomendacje, ale nie ukrywa wyborów produktowych:
- D01: lokalny single-user produkt jako zakres GA; wpływa na storage i uprawnienia.
- D02: Go + Bubble Tea v2/Lip Gloss/Bubbles jest rozstrzygnięte. T02 przypina wersje, kwalifikuje terminale, gramatykę Java, CGO oraz artefakty pięciu OS/arch.
- D03: dostawca LLM rozstrzygnięty przez użytkownika: OpenRouter. Do ustalenia pozostają model, akceptowalny koszt analizy i host referencyjny MCP; zamykane przed T20/T48.
- D04: progi jakości i performance po baseline, przed rozszerzaniem pipeline i odbiorem.
- D05: zasady human identity oraz provenance: lokalny użytkownik nie jest silnie uwierzytelnioną tożsamością organizacyjną. W tym wydaniu bot nie może sam przypisać sobie human_review.
- D06: retencja: lokalnie do usunięcia przez użytkownika; eksport historii wyłącznie świadomą akcją. Zespół wymagający centralnego audytu wymaga osobnego scope.

## 12. Warunki gotowości do wydania
Wszystkie FR mają implementację i dowód odbioru; każdy wspierany OS przeszedł clean install i pełny workflow; nie ma otwartych krytycznych/wysokich błędów bezpieczeństwa ani błędów utraty danych; deterministyczne testy są zielone; analiza spełnia ustalone progi jakości na zbiorze held-out; TUI i agent przechodzą ten sam scenariusz; restore oraz migracja są sprawdzone; dokumentacja, pakiety, licencje i obsługa awarii są gotowe. Akceptacja następuje na konkretnym buildzie z konkretnymi wersjami kontraktów, promptów i datasetu.

## 13. Wykonanie Go: doprecyzowanie odbioru
FR07/08/09 wymagają integracji wszystkich detektorów w pipeline T63, nie tylko osobnych testów. FR20/22 używają gotowego lokalnego API workera T64/T65; kanał MCP ma agent capability. FR10 w trybie hard cap blokuje nowe wywołanie bez wiarygodnej górnej wyceny; atomowe rezerwacje i nierozliczony koszt są trwałe. FR24 obejmuje rzeczywiste pliki AGENTS/role/skills z T68. Kontrakty implementacyjne: GO-EXECUTION.

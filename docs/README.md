# Change Graph — pakiet PRD, implementacji i QA
6 października 2026 • dokumentacja pełnego produktu do codziennego review Java/Spring.

## Dokumenty główne
1. [PRD](PRD.md) — problem, użytkownicy, zakres, 26 FR, 8 NFR, UX, semantyka coverage i warunki GA.
2. [Szczegółowy plan implementacji](IMPLEMENTATION-PLAN.md) — 8 obszarów, milestones, zależności, 70 kart, estymacja i ryzyka.
3. [Plan QA](QA-PLAN.md) — Q01–Q70, 15 rozszerzonych krytycznych scenariuszy, modele, OS, performance, usability i release gates.

Dokumenty uzupełniające: [harness i role](HARNESS.md), [architektura i kontrakty](CONTRACTS.md), [idiomatyczne Go i biblioteki](GO-DESIGN.md), [kontrakty wykonawcze Go](GO-EXECUTION.md), [projekt klawiatury](KEYBINDINGS.md), [zamknięcie review](REVIEW-RESOLUTION.md), [powiązania FR → task → QA](TRACEABILITY.md), [słownik](GLOSSARY.md), [źródła i ograniczenia odczytu](SOURCES.md).

## Jak czyta człowiek
Zacznij od PRD §2–5 oraz §11–12, następnie planu §3/6. Zobacz, czy zakres lokalnego produktu oraz rekomendacje D01–D06 są właściwe. QA pokazuje, jaki dowód będzie potrzebny przed wydaniem. Szacunek **484–756 h**, z20% rezerwą **581–907 h**, dotyczy pełnego zakresu, nie MVP.

## Jak pracuje model z mniejszym kontekstem
Instrukcja Cursor (ręcznie `/task`, autopilot **„pracuj”**, commity): [README w katalogu głównym](../README.md).

Zacznij od [audytu kontekstu](CONTEXT-AUDIT.md), [protokołu](CONTEXT-PROTOCOL.md) i indeksu contexts/Tnn.md dla wybranej karty. Wygenerowany etap zastępuje pełną kartę w promptcie; nie wczytuj obu naraz. [Przepływ danych](DATA-FLOW.md) pokazuje wymagane exports.

1. Wybierz jedną kartę z [listy tasków](IMPLEMENTATION-PLAN.md#5-karty-zadań), której blokery są zakończone.
2. Załaduj tylko aktywny packet z contexts/Tnn.md, potrzebny fragment kontraktu i wymagane exports. Pełna karta pozostaje indeksem zakresu, nie dodatkowym załącznikiem do promptu.
3. Stosuj profil kontekstu16k z HARNESS §6. Całych PRD/QA/HARNESS nie wklejaj do każdego tasku.
4. Uruchom checks właściwego zadania i zachowaj artefakty. Zakończ przez mały handoff ze snapshotem i następną czynnością.
5. Przy zmianie kontekstu zweryfikuj snapshot i status blockerów. Unknown i niezakończone checks pozostają jawne.

Każda karta tasks/Tnn.md jest niezależnym pakietem planistycznym: wynik, rola, blocker edges, allowed scope, port, kryteria i kroki. Dłuższe albo zbyt szerokie zadanie jest dzielone przed implementacją. Role techniczne są kompetencjami; nie oznaczają obowiązku uruchomienia oddzielnego agenta lub zatrudnienia oddzielnej osoby.

## Najważniejsze rozstrzygnięcia
- Implementacja w Go: Bubble Tea v2/Lip Gloss/Bubbles, jeden executable, Homebrew/Scoop; OpenRouter jest produkcyjnym adapterem. Tree-sitter Java używa CGO przy budowie; użytkownik nie potrzebuje Go/JDK. Git jest wymagany do kolekcji zmian.
- CGL służy do semantycznego authoringu, JSON IR do kanonicznego zapisu, View Model do interfejsów.
- Lewa lista kategorii i płaskie pojawiające się kolumny prowadzą do kodu; wejście z wybranej perspektywy.
- Visited, analysis, human review i evidence verification są oddzielne.
- Coverage ma jawny mianownik i macierz; waiver nie podnosi strict coverage.
- Nowy commit unieważnia zależne ustalenia; restart nie gubi potwierdzonych decyzji.
- Harness budowy produktu i harness runtime mają osobne skille, role i uprawnienia.
- Port LLM ma od pierwszego wydania produkcyjny openrouter.Client; wybór modelu jest konfigurowalny.
- Pełny produkt zawiera instalację, aktualizację, recovery, QA, wsparcie i koszt/bezpieczeństwo analizy.

## Zakres materiałów i stan
Podstawą jest siedem odnalezionych rozmów projektu „Review plarform”, w tym udostępniony link. Ograniczenia odczytu i nowe rekomendacje są jawne w SOURCES oraz PRD. Nie odczytano Notion; koniec jednego historycznego PRD był ucięty.

Pakiet jest gotową dokumentacją planistyczną, nie wdrożoną aplikacją. Zadania i testy przyszłego produktu pozostają planned. Sprawdzenie tego pakietu obejmuje strukturę, lokalne linki, brak cykli zależności, mapping wymagań oraz zgodność estymacji; nie oznacza wykonania opisanych testów.

# Dane przekazywane między zadaniami

Normatywny kontrakt developerskiego harnessu. [context-flow.json](context-flow.json) zawiera wszystkie bezpośrednie krawędzie i oczekiwane dane; [contexts/index.json](contexts/index.json) wskazuje manifest jednej karty. Loader nie przekazuje modelowi całego grafu.

## 1. Gotowość a kontekst

`Blocked by` pozostaje warunkiem kolejności. Każda krawędź ma typ:
- **contract:** potrzebna definicja publicznego portu, pól używanych typów, invariantów i wybranego fixture. Implementacja producenta jest dostępna na żądanie.
- **evidence:** potrzebny wynik kwalifikacji, manifest binarki/datasetu lub gate. Kod producenta nie jest wejściem tego zadania.

Przykład T65: od T64 Run/Endpoint/Config i discovery contract; od T34 Recover; od T26 wrapper/retry policy; od T35 RecordFeedback; od T36 ViewQuery/ReviewView; od T69 EvidenceView; od T33 UpdateSnapshot. Nie potrzebuje całych implementacji tych siedmiu kart. Do composition root doczytuje podpisy rzeczywistych konstruktorów i wymagane definicje typów z zaakceptowanych zależności przechodnich.

Zależność przechodnia nie jest domyślnie ładowana. Publiczny artefakt producenta zawiera referencje `requires` do dokładnych wersji/hashów innych typów. Loader przechodzi po nich tylko dla użytych symboli, aż closure jest kompletne. Każdy taki odczyt trafia do materialized manifest i budżetu. Jeżeli brakuje locatora, wykonawca żąda uzupełnienia artefaktu, zamiast wymyślać typ.

## 2. Trzy eksporty producenta

Payload indeksu opisuje [artifact-index.schema.json](schemas/artifact-index.schema.json). Każda karta publikuje indeks trzech kategorii. Nie oznacza to trzech kopii kodu:

| Artifact ID | Zawartość | Czego nie kopiować |
|---|---|---|
| `Tnn:contract` | Wersja, sygnatury/typy lub sekcje dokumentu, invarianty, source locators i requires do użytych kontraktów | Cała implementacja/rozmowa |
| `Tnn:fixture` | Fixture ID, URI, input/expected hashes, snapshot i zakres widoczności | Cały dataset, prywatne źródła, held-out labels do promptów implementera |
| `Tnn:evidence` | Check IDs/status/exit code, revision/build hash, metryki i URI+hash logów/raportów/binary manifest | Całe logi i screenshoty w każdym handoffie |

Kontrakt dokumentacyjny może wskazywać sekcję ADR/grammar zamiast Go symbol. Gdy karta nie ma fixture, indeks fixture jest `not_applicable` z uzasadnieniem, nie pustym fikcyjnym testem. Konsument wymagający rzeczywistego fixture nie zaakceptuje takiego indeksu bez jawnej korekty edge. Wszystkie URI do przyszłych artefaktów w planie są oznaczone planned i nie deklarują, że pliki już istnieją.

Source locator: repo-relative path, rodzaj selektora (Go symbol/Markdown section/JSON pointer), dokładny selector, source file hash i revision. Zakres linii jest cache, a nie jedyną tożsamością symbolu. Zmieniony hash wymaga ponownego rozwiązania selektora. Declared fixture snapshot jest snapshotem wejścia testu, a producer revision identyfikuje implementację; to różne pola.

## 3. Handoff i checkpoint

Schema: [task-handoff.schema.json](schemas/task-handoff.schema.json). Przykład bez fikcyjnego zakończenia: [T61-handoff.planned.json](examples/T61-handoff.planned.json).

Wymagane dane: taskId, stageId, status, revision/tree hash/build hash jeśli dotyczy, krótki summary, wersjonowane artifacts, requiredCheckNames, wykonane checks z evidence hash, completed/remaining criteria, unresolved, nextAction i acceptance/reviewRef. Dane są strukturalne; wolny tekst nie zastępuje statusu testu i identyfikacji źródła.

Checkpoint etapu zachowuje snapshot, skończone i pozostałe kryteria, zmienione symbole, nieukończone operacje i jedną następną czynność. Do promptu kolejnego etapu trafia do250 tokenów summary i locators. Pełny rekord zostaje w repo/state store. Nie zapisujemy chain-of-thought ani całej rozmowy. Nie zmieniamy parent task na done po pojedynczym etapie.

## 4. Przyjęcie przez konsumenta

Loader wykonuje kolejno:
1. Schema validation i zgodność task ID/artifact owner; exact wymagane artifact IDs, brak duplikatów.
2. Producent jest done i accepted, wszystkie wymagane etapy/kryteria zamknięte; brak niewykonanych required checks. Release gate nie może akceptować planned.
3. Każdy required check istnieje, jest passed/exit0, ma evidence URI/hash i odpowiada producer revision. Kwalifikacja bez komendy procesu nadal ma nazwany check i walidowany raport; exit0 oznacza zaakceptowany wynik runnera kwalifikacji, nie wymyśloną komendę shell.
4. Pliki/artefakty faktycznie istnieją, a wyliczone hashe zgadzają się z rekordem. Sprawdzenie samego formatu hash nie jest weryfikacją treści.
5. Contract version i source type closure zgadzają się z manifestem konsumenta. Potrzebny fixture ma expected result i poprawny snapshot. Gate binarki ma właściwy OS/arch i build hash.
6. Zbuduj minimalny materialized packet i policz całość przed wysłaniem modelowi.

JSON Schema nie sprawdza istnienia pliku, spójności grafu, kompletności required checks ani zgodności testu z kodem. To obowiązkowe semantic checks T03, osobno testowane. Pole summary „testy zielone” nie jest dowodem. Nieznany/stale wynik pozostaje blocked dla zależnego wykonania.

## 5. Zmiana kontraktu

Producent publikuje nową contractVersion i hash. `compatible` oznacza zachowanie wymagań istniejących konsumentów; `breaking` wskazuje listę wymagających migracji. Nawet compatible update zmienia materialized manifest i wymaga odświeżenia odczytanych deklaracji; nie wykorzystujemy starego fragmentu kodu z nowym hashem.

Zbiór dotkniętych konsumentów wynika z context-flow oraz `requires` w artefaktach. Zmiana dowodu/builda może unieważnić evidence gate bez zmiany Go API. Równoległa zmiana tego samego portu jest konfliktem do rozwiązania przed konsumpcją. Handoff nie przyznaje uprawnienia do edycji cudzego pakietu poza allowedPaths.

## 6. Przykładowe przekazania

- **T62 → T28:** engine.Mutation/SessionAggregate/SessionStore/CheckpointStore oraz wszystkie wymagane pola; fixture powtórzenia commandId i oczekiwany CommandResult. Nie kod przyszłego engine.Service.
- **T63 → T19:** Result/Catalog/FactBatch z refs, wybrany fixture Spring/API/data/test i manifest omissions; bez całego przykładowego repo w promptcie.
- **T70 → T40:** ActionID/InputScope, registry/ResolveAction i przypadki list/history/focus. Spec pól formularza jest potrzebna T42, nie T40.
- **T51 → T60:** URIs/hash/version/OS/arch pięciu artefaktów, podpisy/licencje i install evidence. Nie kod schedulera i parsera.
- **T56/T57/T52 → T58:** indeks gate i build hash; szczegółowy raport tylko gdy wynik jest failed/missing/stale.

Kryterium poprawnego transferu: nowy model odtwarza typy, fixture, aktualność i następny krok z tego pakietu, a w razie luki potrafi wskazać konkretny brakujący artefakt. Nie musi mieć historii autora.

## 7. Materialized manifest
Przed każdym requestem loader zapisuje task/stage, profile/model/tokenizer version, host/tool counts, doc/source hashes i faktycznie odczytane locators/exports, token counts, output reserve, omissions oraz parent checkpoint. To wynik runtime pomiaru; statyczny context-plan nie udaje materialized manifest. Aktualne checks odnoszą się do jednego revision; wcześniejsze failed runs pozostają w evidence history poza zestawem acceptance.

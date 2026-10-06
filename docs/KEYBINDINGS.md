# Klawiatura TUI — specyfikacja v1

Normatywny projekt do implementacji Go/Bubble Tea. Obejmuje listy, kolumny, kod/dowody, formularze, wyszukiwanie, paletę i modalne potwierdzenia. Jedna tabela bindingów zasila obsługę klawiszy, pomoc i etykiety palety; UI nie utrzymuje trzech rozbieżnych map.

## 1. Fokus i priorytet

Widoczny fokus ma ramkę oraz tekstową nazwę panelu. Tab przechodzi po widocznych panelach w kolejności: kategorie → widoczne kolumny od lewej → szczegóły/dowody → przyciski paska poleceń. Shift+Tab idzie wstecz; kolejność jest cykliczna. Ukryte/nieaktywne panele są pomijane. W wąskim terminalu aktywna kolumna zastępuje ukryte kolumny w kolejności fokusu. Resize zachowuje logiczny focus ID; jeśli panel znika, fokus przechodzi na aktywną kolumnę. Sam fokus/scroll nie zapisuje human_review.

Jedno zdarzenie jest konsumowane najwyżej raz. Priorytet: Ctrl+C → najwyższy modal/potwierdzenie → aktywne pole tekstowe → aktywny panel → globalne akcje przeglądania. Komponent zwracający consumed=true blokuje dalszy dispatch. Zdarzenie wklejenia jest tekstem i nie jest sekwencją skrótów. Domyślne keymap Bubbles wyłączamy lub dopasowujemy do tej tabeli.

Skróty „przeglądanie” działają tylko bez aktywnego pola tekstowego i modalu. Brak dostępnej akcji nie przekazuje klawisza dalej: pokazuje powód w pasku statusu. Tab w modalu pozostaje w nim. Esc zamyka tylko najwyższy poziom i przywraca focus/selection/scroll widoku, który go otworzył.

## 2. Przeglądanie — akcje ogólne

| Klawisz | ActionID | Działanie |
|---|---|---|
| `:` | palette.open | Otwórz paletę wszystkich dostępnych poleceń |
| `?` | help.open | Pokaż pomoc dla bieżącego kontekstu i przejście do pełnej mapy |
| `/` | search.open | Otwórz wyszukiwanie w sesji po semantic title/symbol |
| `f` | filter.open | Otwórz filtry; nie zmieniają mianownika coverage |
| `[` / `]` | history.back / history.forward | Poprzedni/następny wpis historii, z przywróceniem lens/fokusu/scroll |
| Alt+← / Alt+→ | history.back / history.forward | Opcjonalne aliasy historii; podstawowe `[`/`]` działają bez Alt |
| `r` | review.open | Otwórz formularz decyzji dla bieżącego targetu; nie zapisuj decyzji |
| `w` | waiver.open | Otwórz formularz waiver z obowiązkowym uzasadnieniem |
| `a` | analysis.open | Otwórz podsumowanie zakresu i limitu kosztu przed analizą |
| `b` | feedback.open | Otwórz formularz correct/incorrect/missing z komentarzem |
| `x` | job.cancel.open | Otwórz potwierdzenie anulowania wybranego aktywnego zadania |
| `q` | app.quit | Zamknij TUI; worker i rozpoczęta analiza działają dalej |
| Ctrl+C | app.quit | Dostępne w każdym kontekście; stosuje te same zasady niezapisanej treści |

Pasek poleceń pokazuje co najmniej `: Polecenia`, `? Pomoc`, `/ Szukaj`, `q Wyjdź`; na wąskim ekranie skraca tekst, ale przyciski nadal są dostępne przez Tab/Enter. Akcje bez skrótu pozostają w palecie: wybór perspektywy, przejście do coverage, zmiana trybu diff, eksport, wznowienie analizy i odświeżenie widoku. Paleta ma stabilne ActionID; wyszukuje po etykiecie i synonimach, pokazuje aktualny skrót i powód niedostępności.

Akcja review/waiver/analysis/feedback działa na target ID z aktualnego widoku i wersji grafu. Gdy wybrano kategorię bez targetu albo operacja jest niedozwolona, pozostaje niedostępna z wyjaśnieniem. Anulowanie `x` bez wybranego job otwiera listę zadań do wyboru, nigdy nie anuluje wszystkich.

## 3. Kategorie i kolumny

| Klawisz | ActionID | Działanie |
|---|---|---|
| ↑ / ↓ | list.previous / list.next | Poprzedni/następny element, bez zawijania na krańcach |
| Home / End | list.first / list.last | Pierwszy/ostatni element aktywnej listy |
| PageUp / PageDown | list.page.up / list.page.down | Przesuń wybór o widoczną wysokość listy, zachowując granice |
| → / Enter | navigation.open | Otwórz wybrany element w następnej kolumnie; na liściu otwórz szczegóły i ustaw ich fokus |
| ← / Backspace | navigation.parent | Wróć do rodzica; w root brak zmiany z krótkim statusem „Poziom główny” |
| Tab / Shift+Tab | focus.next / focus.previous | Zmień panel bez zmiany zaznaczenia i bez wpisu do historii |
| Esc | navigation.dismiss | Zamknij tymczasowy podgląd; bez niego brak akcji. Nie cofa historii i nie wychodzi z TUI |

Zmiana zaznaczenia nie otwiera automatycznie następnej kolumny. Enter/→ wykonuje świadomy drill-down. Cykl grafu jest odnośnikiem; otwarcie wykonuje jeden skok z wpisem historii, bez nieskończonego rozbudowywania kolumn. Nawigacja może zapisać visited zgodnie z T32, nigdy reviewed.

## 4. Kod, diff i dowody

| Klawisz | ActionID | Działanie przy fokusie podglądu |
|---|---|---|
| ↑ / ↓ | viewport.line.up / viewport.line.down | Przewiń o jedną linię |
| ← / → | viewport.left / viewport.right | Przewiń poziomo o 4 kolumny terminala; nigdy nie zmieniaj poziomu grafu |
| PageUp / PageDown | viewport.page.up / viewport.page.down | Przewiń o wysokość podglądu minus 1 linię |
| Home / End | viewport.top / viewport.bottom | Początek/koniec dokumentu |
| `v` | evidence.mode.next | BASE → HEAD → DIFF, z pominięciem niedostępnego trybu; tryb podpisany |
| Esc | evidence.return | Wróć fokusem do kolumny, która otworzyła dowód; zachowaj podgląd i scroll |
| Tab / Shift+Tab | focus.next / focus.previous | Standardowa zmiana panelu |

Enter w zwykłym tekście podglądu nie zapisuje decyzji ani nie uruchamia linku/komendy z repo. Lista dowodów używa reguł listy, a sam podgląd reguł viewport. Długie linie domyślnie nie są zawijane; poziomy scroll jest ograniczony szerokością treści. Opcja zawijania w palecie wyłącza poziomy scroll z widocznym statusem. Dane ANSI/OSC z repo są renderowane jako bezpieczny tekst.

## 5. Wyszukiwanie, paleta i filtry

Search/palette otwiera pole zapytania z fokusem. Litery, `q`, `r`, `w`, `a`, `b`, `x`, `?`, `:`, `/`, `[` i `]` są tam zwykłym tekstem. ←/→/Home/End edytują pozycję kursora; Backspace/Delete edytują tekst, nie nawigują po grafie. ↑/↓ wybierają wynik poniżej pola, Enter otwiera wybrany wynik. Puste wyniki: Enter nie robi nic i pokazuje „Brak wyników”. Esc zamyka, pozostawiając widok bazowy bez zmian. Wybór wyniku search wykonuje jeden skok historii; samo pisanie zapytania nie zmienia ścieżki.

Filtry otwierają panel z kontrolkami. Tab/Shift+Tab zmienia kontrolkę, Space przełącza checkbox, ↑/↓ zmienia opcję listy. Zastosowanie wymaga aktywowania przycisku „Zastosuj” przez Enter; Esc porzuca robocze zmiany. „Wyczyść” resetuje tylko filtry. Wynik 0 elementów nie usuwa coverage ani wybranych wcześniej decyzji; fokus zostaje na pustej liście z możliwością otwarcia filtrów.

Pomoc jest modalem read-only: ↑/↓ i PageUp/PageDown przewijają, Esc zamyka. Znaki literowe nie wykonują w niej akcji review. Paleta otwarta z paska poleceń działa tak samo jak po `:`.

## 6. Formularze decyzji i potwierdzenia

Formularz ma jawne pola: target/snapshot (read-only), rodzaj decyzji lub verdict, zakres obowiązków, rationale oraz przyciski „Zapisz”/„Anuluj”. Początkowy fokus jest na pierwszym edytowalnym polu, nigdy na „Zapisz”. Waiver i decyzja wymagają niepustego uzasadnienia. Formularz analizy pokazuje zakres/model/limit kosztu i przycisk „Uruchom”.

| Klawisz | Działanie w formularzu |
|---|---|
| Tab / Shift+Tab | Następna/poprzednia kontrolka, z pułapką fokusu wewnątrz formularza |
| Enter w polu jednoliniowym | Następna kontrolka; nie zapisuje formularza |
| Enter w rationale wieloliniowym | Nowa linia |
| Enter na przycisku | Aktywuje ten przycisk |
| Space na checkbox/radio | Zmienia wskazaną opcję |
| Esc | Anuluj formularz; jeżeli zmieniono dane, otwórz pytanie o odrzucenie |
| Ctrl+C | Poproś o wyjście z TUI według reguł poniżej; nie oznacza anulowania job |

Nie ma domyślnego Ctrl+Enter/Ctrl+S ani jednoklawiszowego zapisania review. Jest jedna przenośna ścieżka: Tab do „Zapisz” → Enter. Nieprawidłowy formularz zachowuje treść, pokazuje błąd i przenosi fokus do pierwszego błędnego pola. VERSION_CONFLICT zachowuje rationale i wybory; pokazuje nowy snapshot/wersję i wymaga ponownej świadomej akceptacji. Nie retryuje ludzkiej decyzji na nowej wersji po cichu.

Modal potwierdzenia ma domyślny fokus „Wróć”/„Nie”. Tab/Shift+Tab albo ←/→ wybiera przycisk, Enter wykonuje wybrany. `y`/`n` i litery skrótów nie wykonują akcji. Esc wraca do poprzedniego formularza bez utraty treści. W potwierdzeniu anulowania job wyraźnie podaj jego ID/zakres i informację, że już naliczony koszt może pozostać.

`q` działa wyłącznie w przeglądaniu; w polu wpisuje literę. Ctrl+C w dowolnym kontekście wywołuje app.quit. Bez zmienionego formularza zamyka TUI i przywraca terminal. Z niezapisanym formularzem pyta „Odrzucić zmiany i wyjść?”, domyślnie „Wróć”. Kolejne Ctrl+C podczas tego pytania pozostawia pytanie; nie jest ukrytym force quit. Zamknięcie TUI nie anuluje workera. Przy wysłanej, ale niepotwierdzonej komendzie pokazujemy stan „Wynik nieznany” i nie ponawiamy jej z nowym commandId; przed wyjściem dostępne jest „Sprawdź status” albo „Wyjdź i sprawdź po powrocie”.

## 7. Terminale i zakres konfiguracji

Podstawowy profil używa pojedynczych klawiszy, strzałek, Tab, Enter, Esc oraz Page/Home/End. Alt+strzałki są opcjonalne; `[`/`]` i paleta zapewniają historię. Jeżeli terminal nie przekazuje Shift+Tab, użytkownik przechodzi cyklicznie Tab. Paleta zawiera także przejście do rodzica, początku/końca, wybór panelu i zmianę trybu dowodu. Nie przechwytujemy Ctrl+S/Ctrl+Q/Ctrl+Z ani skrótów kopiowania/wklejania terminala.

Komponenty nie mogą zakładać key release ani rozróżnienia klawiszy, których terminal nie przesyła. Powtórzenie klawisza może powtarzać ruch; akcja mutująca jest blokowana podczas in-flight, a ponowny submit tego samego formularza zachowuje commandId. Wklejenie wieloliniowego tekstu nigdy nie aktywuje przycisku.

GA ma jeden udokumentowany profil. Edytor/remapping użytkownika nie jest dodawany tym uzupełnieniem. Typowane ActionID i centralna tabela pozwalają dodać go później bez zmiany engine. Testy wymagają działania całego workflow w Windows Terminal/PowerShell, xterm oraz Terminal/iTerm2, także bez Alt i myszy.

## 8. Implementacja w Go i właściciele

T70 tworzy `internal/tui/keymap.go`, `actions_registry.go`, `keymap_test.go`, `help.go` i test pomocy. Korzysta z `charm.land/bubbles/v2/key` oraz komponentu help. Typy: `ActionID`, `InputScope`, `BindingSpec`, `ActionAvailability`; `ResolveAction(msg tea.KeyPressMsg, scope InputScope, available ActionAvailability) (ActionID, bool)` jest czystym wyborem akcji. Rejestr zawiera key/help label/scopes/availability; walidator nie pozwala na dwa znaczenia klawisza w jednym scope. Return bool oznacza consumed, również dla rozpoznanej niedostępnej akcji. Passthrough tekstu i paste następuje przed resolverem skrótów przeglądania.

T40 mapuje akcje listy/historii/fokusu na Navigate. T41 viewport/evidence mode. T42 formularze, confirm i quit guards. T43 transport klawiszy i restoration na prawdziwych terminalach. T44 search/filter/palette z rejestru oraz job cancel chooser. Żaden routing klawiatury nie importuje adaptera SQLite ani bezpośrednio nie liczy coverage. ActionID mapuje do tea.Cmd i API silnika dopiero po walidacji formularza.

## 9. Wymagane przypadki QA

| ID | Scenariusz i oczekiwany wynik | Właściciel |
|---|---|---|
| KB01 | Każdy binding ma ActionID/help/scope; duplikat w jednym scope odrzucony; `←` list/viewport ma dwa jawne konteksty | T70 |
| KB02 | `:` i przycisk paska otwierają tę samą paletę; `?` pokazuje aktualną mapę; disabled action ma powód | T70/T44 |
| KB03 | Strzałki/Enter listy otwierają poziom, ← wraca; root boundary/cycle nie zapętlają; Tab nie tworzy historii | T40 |
| KB04 | ←/→ w kodzie przewijają poziomo, Esc oddaje fokus; Page/Home/End i BASE/HEAD/DIFF nie zmieniają review | T41 |
| KB05 | W rationale wpisanie `q:rwa/bx?[]` i wklejenie wielu linii nie uruchamia żadnej akcji; Enter dodaje linię | T42/T70 |
| KB06 | `r` otwiera formularz, dopiero Enter na „Zapisz” wysyła jedną komendę; puste rationale blokuje; conflict zachowuje dane | T42 |
| KB07 | Esc dirty form pyta o odrzucenie; Esc pytania wraca do formularza; Ctrl+C dirty form nie gubi tekstu | T42 |
| KB08 | Search/palette ↑/↓ wybiera wynik; puste wyniki+Enter bez akcji; filtry apply/cancel nie zmieniają coverage denominator | T44 |
| KB09 | Bez Alt, myszy i Shift+Tab cały workflow osiągalny Tab/Enter/paletą i `[`/`]`; resize nie gubi fokusu | T43 |
| KB10 | `q` zamyka czyste TUI i przywraca terminal; worker trwa. `x` wymaga wyboru job i potwierdzenia | T42/T43/T44 |
| KB11 | Ten sam event nie dociera do listy pod modalem; repeat/paste nie daje drugiej decyzji; unknown result zachowuje commandId | T70/T42 |

Fixtures testują sekwencje Msg i state/commands, nie wyłącznie render snapshot. Real terminal qualification sprawdza przekazanie klawiszy, fokusu i odtworzenie trybu terminala. Wszystkie KB są wymagane w istniejącym workflow E2E T55 i odbiorze T58.

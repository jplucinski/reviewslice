# Kontekst zadań developerskich

Zakres: wykonanie planu Go przez modele o ograniczonym oknie. To inny pakiet niż kod analizowanego repo wysyłany przez produkt do OpenRouter. Wszystkie 70 kart mają własny manifest `contexts/Tnn.json`, indeks `contexts/Tnn.md` i małe pakiety etapów. Zadania produktu pozostają planned; dostępny kod, fixtures i wyniki będą mierzone przy implementacji.

## 1. Co wczytuje wykonawca

1. Host sprawdza obowiązujące instrukcje, aktualny revision/tree hash, status blockerów oraz zgodność artefaktów. Instrukcji nadrzędnych nie wolno pomijać, aby zmieścić pakiet.
2. Wybiera aktywny etap z `contexts/Tnn.json`. Do promptu trafia jeden `contexts/Tnn/NN-name.md`, wybrana rola/skill i wymagane bieżące instrukcje. Pełna karta jest dokumentem planistycznym; nie należy dokładać jej drugi raz obok wygenerowanego pakietu.
3. Sprawdza krótkie podsumowania wymaganych exports producentów. `evidence` oznacza gate/raport, nie potrzebę czytania ich implementacji. `contract` oznacza potrzebne sygnatury, pola typów i wybrany fixture, nie cały poprzedni task.
4. Przed zmianą kodu doczytuje właściwy pełny fragment specyfikacji i deklaracje typów. Selektory `mandatoryDetails` zawierają ścieżkę, zakres oraz hash dokumentu. Przy innym hash host ponownie wyznacza zakres; nie używa bez sprawdzenia starych numerów linii.
5. Otwiera tylko implementowany symbol i istotne testy. Odczyt po symbolu zawiera także importy i wymagane deklaracje typów; zamknięcie zależności typów musi być kompletne. Nie wolno usuwać pól DTO lub warunku kontraktu z powodu limitu.
6. Zapisuje wynik etapu i przechodzi do kolejnego z małym checkpointem. Cała karta staje się done dopiero po wszystkich etapach, pełnych required checks i akceptacji.

Manifesty i indeksy są dla loadera/narzędzia. Całe `TASK-MANIFEST.json`, `context-flow.json`, HARNESS, QA-PLAN i katalog handoffów nie trafiają do każdego promptu. Host odczytuje je strukturalnie i przekazuje tylko wybrane rekordy. Link nie jest poleceniem rekurencyjnego ładowania dokumentów.

## 2. Budżet 16k

| Część jednego requestu | Limit referencyjny |
|---|---:|
| Obowiązujące instrukcje hosta/systemu i definicje narzędzi | 3 000 |
| Aktywny packet + rola/skill + fragment spec + handoffy | 4 500 |
| Bieżący kod/test/fixture i komplet potrzebnych typów | 2 500 |
| Zachowana historia wyników narzędzi i checkpoint | 1 500 |
| Zarezerwowany output, w tym tokeny reasoning, jeżeli model je liczy w tym limicie | 3 000 |
| Bufor | 1 500 |
| Razem | 16 000 |

Limity części to podział jednego okna, nie dodatkowe okna. Handoff summaries mają łącznie do800 tokenów w części4500; pojedynczy producer contract do100, evidence gate do60, checkpoint etapu do250. Przekroczenie limitu summary oznacza przekazanie indeksu z URI/symbol i odczyt potrzebnej części. Źródłowy handoff może być większy i pozostaje na dysku; nie obcinamy go.

Host overhead jest mierzony dla faktycznego requestu. Jeżeli wynosi np.5k zamiast3k, dostępna przestrzeń na spec/kod/historię spada o2k. Model z oknem8k nie dziedziczy obietnicy wykonalności tego profilu: należy obliczyć nowy budżet i utworzyć jeszcze mniejszy etap albo użyć większego okna. Sama etykieta „mały model” niczego nie gwarantuje.

Warunek przed wysłaniem: wszystkie rzeczywiście serializowane wiadomości i tool schemas + zaplanowany output + bufor mieszczą się w oknie dostawcy. Mierzemy całość, nie sumę samych plików. Rezerwacja na kolejne tool outputs jest częścią limitu historii; host ponawia kontrolę po odpowiedzi narzędzia.

## 3. Co zostało zmierzone

Audyt dokumentacji używa `ceil(liczba bajtów UTF-8 / 3)` jako wskaźnika planistycznego. Nie jest to pomiar tokenizerem konkretnego modelu i nie jest gwarantowaną górną granicą. Tokenizer nie był dostępny w środowisku audytu. Dokładne tokeny oraz pełny host overhead muszą być sprawdzone na wybranym modelu przy próbie T68 i przed runtime requestem.

Raport podaje oddzielnie: długość starej karty, hipotetyczny koszt otwarcia całych wskazanych dokumentów, koszt nowego startera i koszt doczytania fragmentów. Hipotetyczny scenariusz nie jest twierdzeniem, że wcześniejszy wykonawca faktycznie wczytał wszystkie dokumenty. Kod Go oraz artefakty produktu jeszcze nie istnieją i nie mogły zostać zmierzone.

Właściwy licznik modelu ma pierwszeństwo. Gdy nie ma zgodnego tokenizera, host może użyć skalibrowanego estymatora z dodatkowym zapasem i reakcją na odmowę dostawcy, ale nie może raportować exact count ani guaranteed fit. Przed oznaczeniem kwalifikacji16k jako passed wymagany jest rzeczywisty pomiar/próba modelu oraz zapis konfiguracji.

## 4. Długie operacje i doczytywanie

Kolejność redukcji: nie dokładaj duplikatów → zastąp udane logi statusem i URI → wyrzuć nieaktywną historię po checkpointcie → wybierz jedną rodzinę symboli/fixture → rozpocznij nowy etap. Nie redukuj wymagań, invariantów, dokładnych signatures ani definicji potrzebnych typów.

Jeżeli pojedynczy wymagany kontrakt/type closure nie mieści się w pozostałym budżecie, zadanie wymaga jawnego splitu albo modelu z większym oknem. Loader raportuje BUDGET_EXCEEDED i brakującą liczbę tokenów; nie ucina tekstu w połowie. Przekazany kontekst zawiera omissions i powód. Mały pakiet nie jest dowodem zakończenia całej implementacji.

Przy dowodach E2E/release czytaj indeks wyników oraz tylko failed/missing przypadek. Surowy log zostaje poza promptem. Przy błędzie ładowany fragment musi obejmować przyczynę, stack i wystarczający kontekst; można pobrać kolejną stronę. „Brak błędu na stronie1” nie jest dowodem przejścia testu.

## 5. Etapy karty

Najszersze zadania są rozpisane na checkpointy, np. T65: wire/auth → dispatch → composition/process; T55: lifecycle → surfaces/keyboard → agregacja dowodów; T68: role → skills → próba modelu. Etapy zachowują zakres i godziny karty, nie są dodatkowymi zadaniami ani automatyczną pracą równoległą.

Poprzedni etap przekazuje gotowe symbole i fixtures przez eksport oraz krótki checkpoint. Następny nie ładuje jego implementacji, jeżeli korzysta z publicznego portu; przy integracji może ją doczytać po symbolu. Zmiana shared types w późniejszym etapie wymaga ponownego checka wcześniejszych konsumentów. Task ready_for_review/done dotyczy całego rodzica, a stage checkpoint oznacza jedynie postęp.

## 6. Właściciele i checks

T03 implementuje walidację context plan/handoff i semantic checks opisane w HANDOFF-CONTRACT. T68 dostarcza instrukcje oraz realną próbę profilu16k. T19 pozostaje właścicielem odrębnego context plannera runtime analizującego repo; nie należy przesyłać dokumentów implementacyjnych do modelu analizującego zmianę.

Fixture harnessu sprawdza: nadmiar host overhead, brak miejsca na output, stale document hash, brak typu w closure, kontrakt breaking, brak fixture/evidence, niezgodny revision, overflow logu i checkpoint continuation. Prompt bez całej historii ma umożliwić odtworzenie celu, zakresu i następnego kroku. Status planned i przykładowy JSON nie są dowodem testu produktu.

## 7. Próg 50% i powiadomienie użytkownika

Próg developerskiego kontekstu: całe wejście (system/host, tools, instrukcje, spec, kod i historia) ma mieścić się w 50% rzeczywistego okna modelu. Po przekroczeniu 50% powiadom użytkownika: task/etap, tokeny/okno, procent, pomiar lub szacunek i następny krok. Zapisz checkpoint; przed dalszą pracą zmniejsz kontekst lub rozpocznij nową sesję. Nie obcinaj wymaganych reguł/typów. Brak wiarygodnego licznika zgłoś jako brak możliwości weryfikacji, nie jako zgodność.

Wzór: inputTokens / contextWindowTokens. Próg jest przekroczony przy wartości >0,50; dokładnie 50% jest dozwolone. Dla rzeczywistego okna 16 000 próg to 8 000 tokenów, dla 16 384 — 8 192. Okno pochodzi z konfiguracji wybranego modelu, nie z nazwy profilu. Licz całe serializowane wejście; nie sumuj osobno kategorii tokenów raportowanych już w input (np. cached tokens). Output rezerwujemy osobno: input + outputReserve + safety musi nadal mieścić się w pełnym oknie. Output/history z poprzednich tur liczą się, jeśli wracają w następnym wejściu.

Kontrola: przy starcie/wznowieniu, przed każdym requestem, po wyniku narzędzia oraz zmianie modelu lub kompakcji. Prognoza przekroczenia powoduje powiadomienie przed wysłaniem requestu. Jeśli przekroczenie wykryto dopiero po narzędziu, najpierw powiadom i zapisz checkpoint; nie dokładaj kolejnych materiałów roboczych. Powiadom raz dla danego epizodu przekroczenia, ponownie po powrocie <=50% i kolejnym przekroczeniu. Brak automatycznego resetu hosta oznacza przekazanie checkpointu i wskazanie potrzeby nowej sesji; nie deklaruj, że ją otwarto.

Powiadomienie: „Kontekst T03.1 przekroczył próg 50%: około 8 400 / 16 000 tokenów (52,5%; szacunek). Zapisuję checkpoint i zmniejszam pakiet przed kontynuacją.” To przykład, nie pomiar obecnej rozmowy. Szacunek powyżej progu również wyzwala alarm. Gdy brak zarówno licznika, jak i wiarygodnej estymacji, zgłoś CONTEXT_USAGE_UNKNOWN i nie potwierdzaj dotrzymania limitu. W takim stanie wznowienie wymaga zweryfikowanego mniejszego pakietu lub hosta z pomiarem.

Limity kategorii z §2 są pułapami, a nie przydziałem do jednoczesnego wykorzystania. Efektywny budżet input = min(50% okna, okno − outputReserve − safety). Przy host3000 w profilu16k pozostaje łącznie5000 na packet/spec/role/handoffy/kod/historię. Loader dobiera mniejszy etap na podstawie rzeczywistych danych. Audyt samych dokumentów nie potwierdza zmieszczenia całego zadania w 50%.

T03 dostarcza pomiar/estymację, sygnał powiadomienia, deduplikację i checkpoint gate. T68 przenosi regułę do AGENTS/skills i kwalifikuje ją na rzeczywistym hoście; dokumentacja sama nie uruchamia monitoringu w aplikacji. Polityka dotyczy development harnessu. Runtime analizy repo zachowuje osobne zasady T19/T26/T67.

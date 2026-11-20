# Przegląd od opisu do diffa

Data: 2026-11-16. Status: zatwierdzony w rozmowie, do recenzji tego pliku.

## Cel

Jedno cięcie na zmianie Java. Indeks buduje graf bazowy. Model w workerze dopisuje opis. TUI przerzuca pełnoekranowe karty od streszczenia zmiany do hunków kodu. Człowiek zapisuje decyzję osobno, na ostatniej karcie.

Wejście: jedno repozytorium, `base`, `head`. Wyjście: sesja `REVIEWABLE`, którą da się przejść od streszczenia `ch` do BASE/HEAD/DIFF hunku.

## Poza cięciem

Macierz coverage, detektory Spring/Kafka, checkpoint workera, eksport, pozostałe soczewki interpretacji, węzły `architecture` dla typów Javy, kolumny kategorii, żywy test OpenRouter.

## Jednostki

**Graf bazowy.** Tree-sitter czyta BASE i HEAD. Graf ma jeden węzeł `change` (`ch`) i jeden `behavior` na zmieniony plik (`f1`…`fN`, ścieżki posortowane, id stabilne między uruchomieniami). `before`/`after` to `SourceRef` z katalogu: strona, ścieżka, hash. Krawędź: `ch affects fN`. Sześć wymiarów zostaje `not_analyzed`. Model ich w tym cięciu nie zmienia. Autorstwo plików: `TOOL` / `FACT`. Streszczenie `ch` przed modelem: liczba plików i oba SHA. Tytuł `ch` przed modelem: `Indexed Java change`. Hunk nie jest węzłem.

**Adnotacja.** `gateRunner` zwraca fragment z modelu. Paczka zawiera id, ścieżkę, do 20 nazw symboli, oba hashe i diff. Diff ucięty po 80 liniach ma `truncated: true`. Kolejna paczka zaczyna się, gdy dopisanie następnego pliku przekroczyłoby 12000 znaków promptu. Pliki idą w kolejności ścieżek. W prompcie są tylko te fakty. Odpowiedź jest obcięta limitem tokenów wyjścia.

**Złożenie.** Udana paczka nadpisuje streszczenia i dokleja `risk` oraz `question`. Ostatnia udana paczka wygrywa streszczenie `ch`. Porażka paczki nie cofa paczek, które już weszły. `ApplyAuthoredGraph` kopiuje agregat i podmienia graf. `SessionAggregate.Decisions` zostają.

**Odczyt.** Talia jest projekcją tego grafu i blobów gita. Karta czyta streszczenie węzła i bajty `SourceRef` węzła `behavior`. Hunk nie jest zapisywany.

## Przepływ

`agent` i `tui` idą tą samą ścieżką. `tui` otwiera ekran po jej końcu. Kod wyjścia jest niezerowy tylko wtedy, gdy graf bazowy nie został zapisany. Porażka adnotacji zostawia graf i kończy komendę kodem 0. Stdout `agent` jest JSON-em: `base`, `head`, liczba węzłów, liczba plików oraz `annotation` równe `ok` albo streszczenie `q-annotation`.

1. Indeks. Zły hash, pusta ścieżka albo błąd `ValidateStructure` kończy komendę kodem diagnostyki. Model nie jest wołany. Sesja zostaje jak była.
2. Graf bazowy trafia do sesji od razu. Sesja w stanie innym niż `IN_REVIEW`, `COMPLETED` i `REVIEWABLE` przechodzi w `REVIEWABLE`.
3. Brak `CHANGEGRAPH_OPENROUTER_API_KEY`, brak `CHANGEGRAPH_OPENROUTER_MODEL`, `CHANGEGRAPH_BUDGET_LIMIT_MICROS` równe 0 albo wycena, która nie pokrywa żądania: HTTP nie wychodzi. Graf bazowy zostaje. Na `ch` wisi `q-annotation`.
4. Inaczej wołanie idzie przez `ModelGate`. Wycena tego cięcia: `PricingVersion` niepuste, `ProviderScope` zawiera model z env, `OutputCeiling` równy limitowi tokenów żądania, `InputCeiling` równy długości paczki, `UpperCostMicros` równy budżetowi, `ValidUntil` w przyszłości. Rezerwacja używa tego sufitu. Istniejąca polityka retry zostaje jedyną pętlą powtórzeń.
5. Limit tokenów adnotacji: `CHANGEGRAPH_MODEL_MAX_TOKENS`, a gdy zmienna jest pusta, 2000. Domyślne 256 innych wołań zostaje.
6. Odpowiedź JSON, schema 1.0:

```json
{
  "schemaVersion": "1.0",
  "change": { "id": "ch", "summary": "..." },
  "files": [{ "id": "f1", "summary": "...", "status": "interpretation" }],
  "risks": [{ "id": "r1", "title": "...", "summary": "...", "targetId": "f1", "status": "hypothesis" }],
  "questions": [{ "id": "q1", "title": "...", "summary": "...", "targetId": "ch" }]
}
```

`files.status` i `risks.status` to `interpretation` albo `hypothesis`. Brak tego pola odrzuca paczkę. Pytanie bez `status` zapisuje się jako `HYPOTHESIS`. Zapis w grafie: `INTERPRETATION` albo `HYPOTHESIS`, autor `AGENT`. `interpretation` wymaga, żeby id pliku było w tej paczce. `change.id` równa się `ch`. Id ryzyka i pytania nie zderza się z `ch`, z `fN` ani z id już obecnym w grafie. Kolizja odrzuca paczkę.

Krawędzie dopisku: `r supports targetId`, `targetId raises_question q`. Cel istnieje w grafie bazowym i należy do tej paczki albo jest `ch`.

Cała paczka odpada, gdy JSON jest zły, id jest obce, pojawia się nowa ścieżka, autor `HUMAN` albo wynik `PASSED`.

7. Po przebiegu, w którym choć jedna paczka odpadła albo model w ogóle nie poszedł, graf ma jeden węzeł `question` o id `q-annotation`, autor `TOOL`, status `UNKNOWN`, krawędź `ch raises_question q-annotation`. Streszczenie węzła zaczyna się od jednego kodu: `unconfigured`, `pricing_unavailable`, `batch_rejected` albo `provider_error`, i wymienia id plików odrzuconych paczek. Ponowny przebieg buduje graf od zera, więc węzeł nie dubluje się. Gdy każda paczka się uda, tego węzła nie ma. Zero plików Javy: graf bazowy ze streszczeniem o zerze plików, bez wołania modelu i bez `q-annotation`.

Ponowne `agent` albo `tui` na tym samym SHA składa graf od indeksu i zostawia decyzje człowieka. Inny SHA obsługuje istniejąca invalidacja. Anulowanie kontekstu w trakcie modelu zostawia graf bazowy, jeśli commit już przeszedł, i nie dokleja niedokończonej paczki.

## Talia

Ekran tego cięcia to jedna karta na cały terminal. Kolumny, lista kategorii i soczewki nie są tym ekranem. Po starcie widać pierwszą kartę.

Kolejność talii:

1. Streszczenie `ch`: tytuł, pełne streszczenie, liczba plików, oba SHA, status autorstwa. Po nadpisaniu streszczenia tytuł jest jego pierwszą linią, przyciętą do 80 znaków. Bez nadpisania tytuł zostaje `Indexed Java change`.
2. Jedna karta na każdy `risk`, potem jedna na każdy `question`, w tym `q-annotation`. W obrębie typu kolejność id. Karta ma tytuł i pełne streszczenie.
3. Hunki plików w kolejności `f1`…`fN`.
4. Jedna karta decyzji dla `ch`.

Zero plików Javy daje dwie karty: streszczenie i decyzję.

Model opisuje plik, nie hunk. Linia agenta na karcie hunku to pierwsza linia streszczenia tego pliku. Puste streszczenie zastępuje ścieżka.

Hunk bierze się z diffa `before`/`after` tego pliku, ciętego po nagłówkach `@@`. Brakująca strona jest pustym blokiem. Plik bez linii diffa dostaje jedną kartę ze ścieżką, linią agenta i tekstem `brak diffa`. Nagłówek karty hunku ma co najwyżej 4 linie: ścieżka, numer hunku, linia agenta, opcjonalnie `ciąg dalszy`. Treść dłuższa niż wolne wiersze terminala rozcina się na kolejne karty. To samo cięcie dotyczy streszczenia, ryzyka i pytania. Zawinięta linia liczy się do limitu. Żadna karta nie scrolluje treści.

Góra i dół przerzucają kartę. Na pierwszej górę nic nie robi. Na ostatniej dół nic nie robi. Zmiana rozmiaru terminala rozcina hunki od nowa i zostawia kartę, która zawiera tę samą linię źródła. Karta streszczenia, ryzyka, pytania i decyzji zostaje tego samego rodzaju.

`v` na karcie hunku przełącza `DIFF` → `BASE` → `HEAD` → `DIFF` dla tego samego zakresu linii. Na pozostałych kartach `v` nic nie zmienia. Domyślny tryb hunku to `DIFF`.

Bajty pochodzą z gita dla strony, ścieżki i hasha z `SourceRef`. Hash inny niż blob: karty tego pliku pokazują błąd, drzewo robocze nie jest czytane.

`r` na dowolnej karcie skacze do karty decyzji i nic nie zapisuje. Zapis jest jawnym zatwierdzeniem formularza, autor `HUMAN`, cel `ch`. Zapis nie zmienia streszczenia agenta. Błąd zapisu zostawia tekst formularza i pokazuje błąd silnika.

## Testy

Fałszywy `ModelClient` i małe repozytorium gita. Żywy OpenRouter nie jest wymagany.

- Graf bazowy: jeden `change`, jeden `behavior` na plik, `affects`, `before` na BASE, `after` na HEAD, hashe z katalogu, brak węzłów `architecture`, `ValidateStructure` bez diagnostyk.
- Złożenie: streszczenia podmienione, `risk` podłączony, obce id odrzuca paczkę, wcześniejsza paczka zostaje, `q-annotation` ma powód.
- Bramka: brak klucza albo budżet 0 nie wykonuje HTTP. Wycena pokrywająca żądanie woła model raz.
- Payload z `HUMAN` albo `PASSED` odrzuca paczkę.
- Ponowne złożenie tego samego SHA zostawia zapisaną decyzję `HUMAN`.
- Talia: start pokazuje kartę streszczenia `ch`; dół przechodzi na następną kartę; góra i dół nie scrollują treści; hunk albo streszczenie wyższe niż ekran daje dwie karty, a kontynuacja hunku ma dopisek `ciąg dalszy`; `v` na streszczeniu nie zmienia treści; `v` na hunku przełącza tryb tego samego zakresu; zły hash pokazuje błąd na kartach tego pliku; `r` skacze do decyzji i nie zapisuje jej samo; zapis decyzji ma autora `HUMAN`, cel `ch` i nie zmienia streszczenia agenta; zero plików daje kartę streszczenia i kartę decyzji.
- Odczyt źródła: projekcja zwraca bajty fixture i diff zawiera zmienioną linię.

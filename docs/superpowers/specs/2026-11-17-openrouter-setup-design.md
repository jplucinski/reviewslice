# Token i model przy starcie tui

Data: 2026-11-17. Status: zatwierdzony w rozmowie, do recenzji tego pliku.

## Cel

Gdy token albo model OpenRouter nie jest ustawiony, `changegraph tui` pyta zanim otworzy talię. Wpisany token i wybrany model lądują w pliku w katalogu stanu. Następne uruchomienie nie pyta. `agent` czyta ten sam plik i nie rysuje kart.

## Poza cięciem

Zmiana endpointu z karty, lista ulubionych, podmiana zapisanego tokena gdy env już go podaje, żywy test przeciwko openrouter.ai.

## Rozstrzygnięcie

Token i model rozstrzygają się osobno. Dla każdej wartości:

1. Zmienna środowiska, gdy jest niepusta.
2. Pole pliku, gdy jest niepuste.
3. Karta. Tylko `tui`.

Env wygrywa i nie jest kopiowany do pliku. `CHANGEGRAPH_OPENROUTER_API_KEY` i `CHANGEGRAPH_OPENROUTER_MODEL` zostają tymi zmiennymi.

Plik to `openrouter.json` w katalogu stanu (`--state-dir`, a gdy go nie ma, `.changegraph` przy repo). Tryb `0600`. Brak pliku albo puste pole to brak wartości. Zapis jednego pola nie czyści drugiego. Zapis jest atomowy.

`agent` nie ma kroku 3. Brak tokena albo modelu zostawia graf bazowy, `q-annotation` ze streszczeniem od `unconfigured` i kod wyjścia 0. HTTP czatu nie wychodzi. To jest ten sam wynik co w specu przeglądu z 2026-11-16.

## Karty

Karty są przed `authorReview`.

Karta tokena, gdy token jest pusty. Jedno pole, znaki zamaskowane. Enter z niepustym tekstem zapisuje `apiKey` i idzie dalej. Enter z pustym polem albo Esc nic nie zapisuje. Talia wstaje, adnotacja jest `unconfigured`.

Karta modelu, gdy token już jest, a model jest pusty. Lista przychodzi z `GET` pod Bearer tego tokena. URL to ten sam host co endpoint czatu i ścieżka `/api/v1/models`. Domyślny czat zostaje `https://openrouter.ai/api/v1/chat/completions`, więc lista to `https://openrouter.ai/api/v1/models`. `CHANGEGRAPH_OPENROUTER_ENDPOINT` podmienia host także dla listy. Dozwolone hosty są te same co dziś: openrouter.ai albo loopback.

Wiersz listy to `id` modelu. Wpisywany tekst filtruje po podciągu id. Góra i dół przesuwają wybór. Enter zapisuje `model` i otwiera talię. Esc nie zapisuje modelu. Talia wstaje, adnotacja jest `unconfigured`, token zostaje w pliku.

Błąd listy (sieć, 401, pusta albo nieczytelna odpowiedź) pokazuje ten błąd. Esc idzie do talii bez modelu. Gdy token pochodzi z pliku albo z karty, Enter wraca do karty tokena i kolejny zapis podmienia `apiKey` w pliku. Gdy token pochodzi z env, Enter nie zapisuje pliku: env i tak wygrywa, a karta mówi, że odrzucony został klucz ze środowiska.

`openrouter.New` nadal wymaga klucza i modelu naraz. Lista nie idzie przez `New`.

Doctor i logi nie drukują `apiKey`. Istniejący redactor zostaje.

## Testy

- Oba env ustawione: kart nie ma, plik nie powstaje.
- Plik ma oba pola, env puste: kart nie ma, klient dostaje wartości z pliku.
- Brak tokena: Enter zapisuje klucz, drugie uruchomienie nie pyta o token.
- Token jest, modelu nie ma: lista z fixture HTTP, Enter zapisuje wybrane id.
- Pusty token albo Esc na modelu: talia wstaje, adnotacja zaczyna się od `unconfigured`, HTTP czatu nie wychodzi.
- 401 na liście: model nie trafia do pliku, Enter wraca do karty tokena.
- `agent` przy pustej konfiguracji nie czyta stdin.

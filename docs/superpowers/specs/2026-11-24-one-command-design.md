# Jedna komenda review

Data: 2026-11-24. Status: zatwierdzony w rozmowie, do recenzji tego pliku.

## Cel

W terminalu `changegraph` bez podpolecenia prowadzi przez review własnego repozytorium. `init`, `analyze` i `tui` zostają i działają jak dziś.

## Poza cięciem

Wygląd talii i treść demo. Zmiana tego, co robią `init`, `analyze` i `tui`. Nowe flagi wymuszające analizę albo pominięcie pytania.

## Wejście

Bez podpolecenia i gdy stdin jest terminalem, startuje ścieżka z sekcji „Ścieżka”. Działają dotychczasowe `--repo` i `--state-dir` oraz `--base` i `--head` z tymi samymi domyślnymi zakresami co przy `tui`.

Gdy nie da się ustalić, czy stdin jest terminalem, obowiązuje ta sama droga co przy braku terminala.

Bez terminala komenda zwraca dotychczasowy błąd użycia: kod `USAGE`, opis `expected a subcommand`, następna czynność `run changegraph --help`, kod wyjścia 2. Nie tworzy katalogu stanu i nie uruchamia analizy. Podane flagi tego nie zmieniają.

`changegraph demo` oraz `init`, `analyze`, `tui` i pozostałe podpolecenia nie wchodzą w to pytanie. Same nie pytają o nową analizę.

## Ścieżka

Katalog stanu powstaje tak jak przy `init`.

Brak pliku `cli-session.json` oznacza od razu `analyze` dla bieżącego zakresu, potem `tui`. Pytania nie ma.

Plik z czytelnym `sessionId` daje jedną linię na stderr: `Nowa analiza? [t/n] `. Odpowiedź jest jedną linią ze stdin, obciętą i bez względu na wielkość liter.

- `t`, `tak`, `y`, `yes` wywołują `analyze` dla bieżącego zakresu, potem `tui`. `analyze` podmienia wskazanie w `cli-session.json` na nową sesję. Poprzednia sesja zostaje w bazie stanu.
- `n`, `nie`, `no` oraz pusta linia nie wywołują `analyze`. Otwierają zapisaną sesję tą samą drogą co `changegraph tui`, łącznie z opisem zmiany, który `tui` buduje.
- Każda inna odpowiedź wypisuje tę samą linię ponownie i czeka na kolejną.

Nieczytelny plik sesji albo pusty `sessionId` kończy się tym samym błędem co `tui`: kod `SESSION_NOT_FOUND`. Pytania nie ma i analiza nie startuje.

Przerwanie procesu zostaje przy sygnale. Osobnej obsługi końca stdin nie ma: ponowne pytanie trwa, dopóki odpowiedź nie jest rozpoznana albo proces nie zostanie przerwany.

## Skład

Decyzja jest czystą funkcją: terminal, stan pliku sesji i ewentualna odpowiedź dają jedną z czynności: błąd użycia, błąd sesji, pytanie, samo `tui`, albo `analyze` i potem `tui`. Funkcja nie czyta terminala i nie woła poleceń.

`RunE` gołego `changegraph` siedzi w składzie `cmd/changegraph`, po zbudowaniu korzenia. Sprawdza stdin, czyta linię, woła decyzję i uruchamia istniejące polecenia. Ciał `init`, `analyze` i `tui` nie kopiuje.

## Testy

- stdin nie jest terminalem: błąd `USAGE`, bez zapisu stanu i bez analizy
- terminal, brak pliku sesji: `analyze`, potem `tui`, bez pytania
- terminal, czytelna sesja, odpowiedzi `t`, `tak`, `y`, `yes`: `analyze`, potem `tui`
- te same warunki, odpowiedzi `n`, `nie`, `no` i pusta linia: tylko `tui`
- inna odpowiedź wypisuje pytanie drugi raz; następna rozpoznana odpowiedź idzie właściwą gałęzią
- nieczytelny plik sesji: `SESSION_NOT_FOUND`, bez pytania i bez analizy
- `init`, `analyze` i `tui` wywołane po nazwie nie wypisują `Nowa analiza?`

README opisuje gołe `changegraph` jako wejście w terminalu i zostawia trzy polecenia jako ręczną ścieżkę.

# Ekran review

Data: 2026-11-25. Status: zatwierdzony w rozmowie, do recenzji tego pliku.

## Cel

`changegraph demo` i `changegraph tui` otwierają jeden ekran. Od pierwszej klatki widać zmianę tak, jak w zwykłym review: lista plików obok kodu przed i kodu po. Zdanie zmiany jest nad kodem. Graf dokłada się obok i nie chowa kodu.

## Poza cięciem

Formularz decyzji, szukanie i paleta. Zostają przyciskami, które już są, i nie wchodzą w tę klatkę. Usunięcie dotychczasowego modelu kolumn z `internal/tui/model.go` i talii z `internal/tui/deck.go`. Te pliki zostają w repozytorium. Komendy przestają je uruchamiać jako ekran review.

## Pierwsza klatka

Nad kodem jest jedno zdanie. Na starcie jest to zdanie węzła zmiany.

Obok siebie są trzy kolumny: lista, przed, po. Oba kody są wyrównane tym samym skryptem edycji: linia bez zmiany stoi naprzeciw linii bez zmiany, wstawienie ma pustą lewą stronę, usunięcie ma pustą prawą. Przewijanie rusza obie strony o tyle samo. Wejście w plik, którego przewinięcia jeszcze nie ma, staje na pierwszej linii, która nie jest tą samą po obu stronach. Linia zmieniona, wstawiona albo usunięta zaczyna się od `!` w obu kolumnach. Kolor może dojść do tego znaku. Bez koloru znak zostaje.

Nowy plik ma pustą lewą kolumnę i napis `Tego pliku wcześniej nie było`. Prawa kolumna jest źródłem. Usunięty plik ma napis `Plik został usunięty` w prawej kolumnie i stare źródło w lewej.

Demo startuje od kategorii Zachowanie, na `Order.java`, na linii z `total`.

## Kolumna pliku

Right na pliku otwiera kolumnę ryzyk i pytań tego pliku, między listą a kodem. Kod zostaje. Fokus przechodzi na tę kolumnę. Wybór ryzyka albo pytania podmienia zdanie nad kodem na zdanie tego elementu i zostawia plik. Left zabiera tylko tę kolumnę i wraca fokus do listy.

Plik bez ryzyk i bez pytań otwiera kolumnę z jednym wierszem `brak`.

Każdy plik pamięta własne przewinięcie. Zamknięcie kolumny ryzyk go nie rusza.

## Kategorie

Nagłówek listy to nazwa kategorii. `[` i `]` przełączają ją w tej kolejności: Cel, Zachowanie, Architektura, Dane, Kontrakty, Integracje, Runtime, Implementacja, Dowody, Ryzyka/Pytania, Coverage.

Zachowanie pokazuje pliki. Wybór pliku przełącza kod. Cel pokazuje węzeł zmiany i węzeł intencji. Wybór podmienia zdanie i zostawia kod ostatniego pliku. Ryzyka/Pytania pokazuje ryzyka, potem pytania. Wybór podmienia zdanie i pokazuje kod pliku, którego element dotyczy. Pozostałe kategorie, gdy nie mają węzłów, zostają na liście.

Pusta kategoria ma jeden wiersz. Ocena wymiaru daje status i powód: `affected` to `dotyczy`, `unaffected` to `nie dotyczy`, `unknown` to `nie wiadomo`, `not_analyzed` to `nie sprawdzano`. Wymiary siedzą przy kategoriach: behavior przy Zachowaniu, architecture przy Architekturze, data przy Danych, contracts przy Kontraktach, integrations przy Integracjach, runtime przy Runtime. Kategoria bez węzłów i bez oceny ma wiersz `brak elementów`. Kod zostaje na ostatnim pliku.

Plik elementu ryzyka albo pytania jest końcem krawędzi wychodzącej z tego elementu. Brak takiej krawędzi zostawia kod ostatniego pliku.

## Klawisze

Tab przenosi fokus do przodu: lista, kolumna ryzyk gdy jest otwarta, kod, z powrotem lista. Shift+Tab idzie w drugą stronę.

Góra i dół na liście albo na kolumnie ryzyk zmieniają wiersz. Góra i dół na kodzie przewijają obie strony.

Right na wierszu pliku otwiera kolumnę ryzyk i pytań. `q` i Ctrl+C zamykają ekran.

## Szerokość

Szerokość liczy się w kolumnach terminala.

Od 120 kolumn widać listę, otwartą kolumnę ryzyk i obie strony kodu.

Od 80 do 119 otwarta kolumna ryzyk zastępuje listę. Linia zdania zaczyna się od nazwy pliku, przecinka i spacji, potem jest zdanie. Zamknięcie ryzyk przywraca listę.

Poniżej 80 widać jedną stronę kodu i linię z nazwą pliku. Domyślna strona to po. Left, gdy kolumna ryzyk jest zamknięta i fokus jest na kodzie, pokazuje przed. Ponowny Left zostawia przed. Right na kodzie w tym widoku wraca na po. Right na pliku nadal otwiera ryzyka: kolumna ryzyk staje nad tą jedną stroną kodu, kod zostaje widoczny. Left przy otwartych ryzykach zamyka je i nie przełącza strony.

Poszerzenie albo zwężenie okna zostawia fokus, wybrany wiersz, otwarcie ryzyk i przewinięcie pliku. Powrót do szerokości od 80 kolumn pokazuje obie strony kodu w tym samym miejscu przewinięcia.

## Skład

Ekran jest jednym typem w `internal/tui`. Bierze graf i teksty plików. `changegraph demo` podaje graf i teksty z `walk.DemoReview`. `changegraph tui` podaje graf sesji i teksty, które już ładuje do talii. Trzy stałe panele z `cmd/changegraph/demo_screen.go` znikają.

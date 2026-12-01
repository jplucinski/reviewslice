# Change Graph

Lokalne review zmiany w repozytorium Java. Change Graph bierze dwie rewizje Gita, składa z nich graf zmiany i pokazuje go jako talię kart: co się zmieniło, jakie jest ryzyko, jakie pytanie zostało otwarte i jak wygląda kod przed oraz po. Model może opisać zmianę. Decyzję zapisuje człowiek.

Graf nie jest dowodem, że zmiana jest poprawna. Jest mapą tego, co trzeba przeczytać i rozstrzygnąć.

## Demo

Bez repozytorium, klucza i modelu:

```bash
go run ./cmd/changegraph demo
```

Od razu widać zdanie zmiany, listę plików i kod przed oraz po. `Order.java` otwiera się na linii z `total`. Oba kody przewijają się razem.

| Klawisz | Efekt |
| --- | --- |
| `↑` `↓` | Plik na liście albo przewijanie kodu |
| Tab | Lista, ryzyka pliku, kod |
| `→` | Ryzyka i pytania tego pliku |
| `←` | Zamknięcie tej kolumny |
| `[` `]` | Kategoria listy |
| `q` | Wyjście |

## Review własnego repozytorium

Potrzebny jest Git i repozytorium. Opis zmiany woła model przez OpenRouter. Klucz i model można podać zmiennymi albo wpisać na pierwszym ekranie `tui`.

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
```

W terminalu jedna komenda zleca analizę i otwiera talię:

```bash
changegraph
```

Gdy nie ma zapisanej sesji, komenda zleca analizę bieżącego zakresu i otwiera talię. Gdy sesja jest, na stderr pyta `Nowa analiza? [t/n]`. `t`, `tak`, `y` albo `yes` zleca nową analizę. `n`, `nie`, `no` albo sam Enter otwiera zapisaną sesję. Poza terminalem ta komenda zwraca błąd użycia. `--base` i `--head` działają tak samo jak przy `tui`.

Ręcznie:

```bash
changegraph init
changegraph analyze
changegraph tui
```

`init` sprawdza, że ścieżka jest repozytorium, i przygotowuje katalog stanu. `analyze` zapisuje snapshot oraz sesję i zleca analizę lokalnemu workerowi. `tui` buduje opis tej zmiany i otwiera talię. Domyślny zakres to rodzic `HEAD` oraz `HEAD`. Inny zakres: `--base` i `--head`.

Stan leży w `<repo>/.changegraph`, chyba że podasz `--state-dir`. `--repo` wskazuje inne repozytorium niż bieżący katalog.

Zmienne modelu:

| Zmienna | Znaczenie |
| --- | --- |
| `CHANGEGRAPH_OPENROUTER_API_KEY` | Klucz OpenRouter |
| `CHANGEGRAPH_OPENROUTER_MODEL` | Id modelu |
| `CHANGEGRAPH_OPENROUTER_ENDPOINT` | Opcjonalny adres API |
| `CHANGEGRAPH_MODEL_MAX_TOKENS` | Limit tokenów odpowiedzi |
| `CHANGEGRAPH_MODEL_TIMEOUT` | Timeout wywołania |
| `CHANGEGRAPH_BUDGET_LIMIT_MICROS` | Limit kosztu w mikrojednostkach |

Sam indeks zmienionych plików Java, bez talii:

```bash
changegraph index
```

`index` wymaga binarki zbudowanej z CGO i kompilatorem C. Budowa bez CGO kończy się kodem `CGO_REQUIRED`.

## Polecenia

Wspólne flagi: `--repo`, `--state-dir`.

| Polecenie | Co robi |
| --- | --- |
| `changegraph` | W terminalu: analiza i talia. Pyta, gdy sesja już jest |
| `demo` | Przygotowana talia, bez repozytorium |
| `init` | Sprawdza repozytorium i katalog stanu |
| `analyze` | Zapisuje snapshot, otwiera sesję, zleca analizę |
| `tui` | Otwiera talię zapisanej sesji |
| `agent` | Zapisuje opis zmiany jako JSON na stdout |
| `index` | Indeks zmienionych plików Java między dwiema rewizjami |
| `status` | Sesja, snapshot, zadanie i feedback |
| `feedback --target ID --verdict correct\|incorrect\|missing` | Ocena twierdzenia |
| `export --output plik --format json\|markdown\|cgl` | Raport tej sesji |
| `validate --file eksport.json` | Czy eksport dotyczy tego samego snapshotu |
| `resume` | Wznawia zapisane zadanie analizy |
| `serve` | Trzyma workera do przerwania |
| `doctor` | Lokalny raport diagnostyczny, nic nie wysyła |
| `mcp` | Semantyczne API na stdio |
| `version` | Wersja binarki |

Błąd na stderr ma kod i następną czynność. `validate` dla innego snapshotu kończy się kodem `ARTIFACT_SHA`.

## Budowa

Go 1.27.1, zgodnie z `go.mod`. Go jest potrzebne do budowy. Uruchomiona binarka nie wymaga Go ani JDK. Do czytania zmiany potrzebny jest Git.

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
go test ./...
```

Windows:

```powershell
go build -trimpath -o bin\changegraph.exe .\cmd\changegraph
```

## Zakres

To narzędzie dla jednej osoby i jednego repozytorium na sesję. Nie merguje zmian, nie poprawia kodu i nie wysyła telemetrii.

Szerszy opis produktu, w tym ekran kategorii i coverage, jest w [docs/PRD.md](docs/PRD.md). Praca nad kodem tego repozytorium: [AGENTS.md](AGENTS.md) i [docs/README.md](docs/README.md).

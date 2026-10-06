# Kontrakt pracy — `cmd/changegraph`

Wersja kontraktu: 1. Status: aktywny dla T01.

## Moduł i toolchain

| Pole | Wartość |
| --- | --- |
| Moduł Go | `github.com/jedrz/changegraph` |
| Pliki modułu | `go.mod`, `go.sum` (jeden moduł, bez podmodułów) |
| Minimalny `go` directive | `1.20` (kwalifikacja i przypięcie toolchain w T02) |
| Composition root | `cmd/changegraph` — jedyne `package main` produktu |

Binarka `changegraph` nie wymaga zainstalowanego Go ani JDK w czasie uruchomienia; Go jest wymagany wyłącznie do budowy i testów deweloperskich.

## Układ repozytorium (skrót)

Szczegółowy układ pakietów: `docs/GO-EXECUTION.md` §1. Na T01 istnieją tylko:

- `cmd/changegraph/main.go` — entrypoint
- `cmd/changegraph/main.md` — ten kontrakt

Kolejne karty dodają `internal/…` bez zmiany reguły jednego modułu.

## Polecenia build

Wykonuj z katalogu głównego repozytorium (clean clone):

```bash
go build -trimpath -o bin/changegraph ./cmd/changegraph
```

Na Windows:

```powershell
go build -trimpath -o bin\changegraph.exe .\cmd\changegraph
```

Oczekiwany wynik: exit code `0`, plik wykonywalny w `bin/`.

## Polecenia check (lokalne i CI)

Kolejność zgodna z `.github/workflows/check.yml`:

```bash
gofmt -l .
go vet ./...
go test ./... -count=1
go build -trimpath -o /dev/null ./cmd/changegraph
```

`gofmt -l .` musi zwrócić pusty stdout (brak plików do formatowania). Wszystkie komendy kończą się kodem `0`.

## Fixture probe (T01)

| ID | Opis | Wejście | Oczekiwany wynik |
| --- | --- | --- | --- |
| `T01-probe-version` | Subcommand `version` | `go run ./cmd/changegraph version` | stdout `0.0.0-dev`, exit `0` |

## Eksporty harnessu

- `T01:contract` — ten dokument oraz `go.mod` / polecenia powyżej
- `T01:fixture` — `T01-probe-version`
- `T01:evidence` — `evals/evidence/T01/` po wykonaniu checków na danej rewizji

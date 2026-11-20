# T51 — lokalny build windows/amd64

Ten plik zapisuje buildy uruchomione na tej maszynie. Nie ustawia statusu karty. Cztery pozostałe platformy nie były budowane. SBOM, podpis, licencje i clean start nie były uruchomione.

Drzewo było brudne (`vcs.modified=true`). Ten hash nie jest kandydatem wydania.

## Platformy

| Platforma | Stan | SHA256 | Rozmiar | Revision |
| --- | --- | --- | --- | --- |
| windows/amd64 | lokalny build z parserem, brudne drzewo | `f8a9af60537bc748409811f424f9c3446773dc5c7b0b57b173a7a0c72b5484aa` | 33077052 | `46a593be1ce079124ea0c0c84bff9303d7b35d17` |
| linux/amd64 | nie budowano | — | — | — |
| linux/arm64 | nie budowano | — | — | — |
| darwin/amd64 | nie budowano | — | — | — |
| darwin/arm64 | nie budowano | — | — | — |

## windows/amd64

Plik: `dist/changegraph.exe`. Katalog `dist/` jest w `.gitignore`.

Komenda, exit 0:

```
CGO_ENABLED=1 CC=gcc go build -trimpath -ldflags "-X main.releaseVersion=0.0.0-dev -linkmode=external -extldflags=-static" -o dist/changegraph.exe ./cmd/changegraph
```

Potem, exit 0: `version`, `go version -m`, `sha256sum`, `wc -c`, `objdump -p`, `changegraph index --repo . --base HEAD~1 --head HEAD`.

- `version` wypisał `0.0.0-dev`
- `go version -m`: `CGO_ENABLED=1`, `vcs.modified=true`, `github.com/tree-sitter/go-tree-sitter v0.25.0`, `github.com/tree-sitter/tree-sitter-java v0.23.5`
- SHA256 `f8a9af60537bc748409811f424f9c3446773dc5c7b0b57b173a7a0c72b5484aa`, rozmiar 33077052
- `objdump -p` pokazał `KERNEL32.dll` oraz `api-ms-win-crt-convert-l1-1-0.dll`, `api-ms-win-crt-environment-l1-1-0.dll`, `api-ms-win-crt-filesystem-l1-1-0.dll`, `api-ms-win-crt-heap-l1-1-0.dll`, `api-ms-win-crt-locale-l1-1-0.dll`, `api-ms-win-crt-math-l1-1-0.dll`, `api-ms-win-crt-private-l1-1-0.dll`, `api-ms-win-crt-runtime-l1-1-0.dll`, `api-ms-win-crt-stdio-l1-1-0.dll`, `api-ms-win-crt-string-l1-1-0.dll`
- `index` na ostatniej zmianie tego repozytorium wypisał `files: 0`, bo ten commit nie zmienia plików Java. Test `TestIndexRepoJavaFile` ma pliki i symbole.

## GoReleaser, tylko windows/amd64

`git remote -v` jest puste. `goreleaser check` kończy się exit 1: `no remote configured to list refs from`.

Komenda, exit 0:

```
goreleaser build --snapshot --id windows-amd64 --clean --skip=before
```

Wynik: `dist/windows-amd64_windows_amd64_v1/changegraph.exe`, `version` wypisał `0.0.0-snapshot`, SHA256 `e142be03b953e52eda44801a545adc4a40015943d36ac61c5b2d5bbeed41f48f`, rozmiar 30327257. Katalog `dist/` jest w `.gitignore`. GoReleaser podał `commit=none`. To nie jest tag wydania.

## Czego ten build nie zamyka

Linux, macOS, checksums pięciu artefaktów, SBOM, licencje, clean start, Homebrew, Scoop, Winget i bramka wydania pozostają niezrobione.

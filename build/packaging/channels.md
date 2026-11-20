# T60.1 — Kanał Windows

Etap zapisuje kanał Windows z istniejącego artefaktu. Ten zapis nie ustawia statusu karty T60. `T60:qualification` ma `command: null` i nie była uruchomiona. Null nie jest exit 0. Check pozostaje pending.

Decyzja właściciela (2026-11-15): zapisać sam kanał Windows. Homebrew dla macOS i Linux zostaje pending. Te platformy nie były budowane w tym etapie. Nie mają URL ani SHA256. `brew install` nie był uruchomiony.

Decyzja właściciela (2026-11-15): tak. Do allowedPaths doszło `build/packaging/manifests/winget/`. Manifest Winget jest dla windows/amd64. Homebrew macOS/Linux zostaje pending, bez URL i bez SHA256.

## Kanały

| Kanał | Platforma | Stan | URI | SHA256 |
| --- | --- | --- | --- | --- |
| Windows, lokalny artefakt | windows/amd64 | zapisany | `file:///C:/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe` | `36458ae592a632b191452c37cac4abba741dd28d7e0d7ba7e9ce79783cc38cd8` |
| Winget, lokalny manifest | windows/amd64 | zapisany lokalnie; katalog publiczny pending | `file:///C:/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe` | `36458ae592a632b191452c37cac4abba741dd28d7e0d7ba7e9ce79783cc38cd8` |
| Homebrew | darwin/amd64 | pending | — | — |
| Homebrew | darwin/arm64 | pending | — | — |
| Homebrew | linux/amd64 | pending | — | — |
| Homebrew | linux/arm64 | pending | — | — |

Nazwa tap i nazwa bucket pozostają pending. Właściciel nie wybrał nazwy, więc ten etap jej nie zapisuje.

## Artefakt windows/amd64

Plik sprawdzony na dysku przed zapisem hasha. SHA256 zgadza się z wartością właściciela.

- URI: `file:///C:/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe`
- SHA256: `36458ae592a632b191452c37cac4abba741dd28d7e0d7ba7e9ce79783cc38cd8`
- Rozmiar: 30326697 bajtów
- Revision: `6f2c1f8c78002b6b6d8ddf2bb9a66a074551eb1c`
- Wersja programu z zapisu T51: `0.0.0-dev`. Ten etap nie uruchamiał binarki ponownie.
- Plik leży poza repozytorium

Lokalny manifest: `build/packaging/bucket/changegraph.json`. Ma ten sam URI, SHA256, architekturę 64-bit i zadeklarowaną zależność Git. To zapis artefaktu, nie opublikowany bucket. Instalacja Scoop na czystym systemie pozostaje pending.

`build/packaging/Formula/changegraph.rb` nie powstaje w tym etapie. Homebrew macOS/Linux nie ma URL ani SHA256.

Lokalny manifest Winget: `build/packaging/manifests/winget/changegraph.windows-amd64.installer.yaml`. Platforma windows/amd64 jest w nim architekturą `x64`. `InstallerUrl` to lokalny URI. `InstallerSha256` to hash z `sha256sum` wykonanego przed zapisem. Identyfikator wydawcy pozostaje pending i nie jest w pliku. `PackageVersion` nie jest w pliku: wcześniejszy zapis T51 podaje `0.0.0-dev`, a ta sesja nie uruchamiała binarki. Publikacja w katalogu Winget pozostaje pending. `winget install` pozostaje pending. Poprawny plik nie jest akceptacją publicznego katalogu.

## Klauzule

| Klauzula | Stan |
| --- | --- |
| Kanał Windows z URI i SHA256 | zapisany po `sha256sum` exit 0 |
| Homebrew macOS/Linux | pending, bez URL i bez SHA256 |
| `brew install` / upgrade | pending |
| Scoop install / update na czystym Windows | pending |
| version / doctor / upgrade / uninstall i zachowanie danych sesji | pending |
| Manifest Winget windows/amd64 | zapisany lokalnie po `sha256sum` exit 0; katalog publiczny, identyfikator wydawcy i `winget install` pending |
| Nazwa tap/bucket właściciela | pending |
| `T60:qualification` | pending, command null |

## Komendy tego etapu

`sha256sum`, exit 0:

```
sha256sum "/c/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe"
```

Wynik: `36458ae592a632b191452c37cac4abba741dd28d7e0d7ba7e9ce79783cc38cd8`.

`wc -c`, exit 0:

```
wc -c "/c/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe"
```

Wynik: `30326697`.

`T60:qualification` nie ma komendy. Brak exit code.

## Komendy zapisu manifestu Winget

`sha256sum`, exit 0:

```
sha256sum "/c/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe"
```

Wynik: `36458ae592a632b191452c37cac4abba741dd28d7e0d7ba7e9ce79783cc38cd8`.

`wc -c`, exit 0:

```
wc -c "/c/Users/jedrz/AppData/Local/Temp/reviewslice-T51/windows_amd64/changegraph.exe"
```

Wynik: `30326697`.

## Checkpoint

Zapisany kanał Windows w `build/packaging/channels.md` i `build/packaging/bucket/changegraph.json`. Zapisany lokalny manifest Winget w `build/packaging/manifests/winget/changegraph.windows-amd64.installer.yaml`. Karta T60 pozostaje bez statusu done. `T60:qualification` pozostaje pending.

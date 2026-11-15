# Autopilot ledger (koordynator)

Tryb: użytkownik mówi **„pracuj”** → kolejka kart liniowo, **jeden subagent na kartę/etap**, cisza między kartami, kontakt tylko przy **BLOCKED**. To samo odcięcie kontekstu obowiązuje przy jednej karcie (`/task Tnn`, `Tnn.k`): koordynator nie wczytuje pakietu.

## Polityka commitów

- **Każda ukończona karta (task)** kończy się **jednym commitem** na bieżącej gałęzi (pre-commit hooki bez `--no-verify`). W tym samym commicie są pliki karty, `status` w `docs/contexts/Tnn.json` i wiersz tego ledgera. Osobny commit ledgera nie powstaje.
- Commit tylko gdy required checks karty są zielone (patrz AGENTS.md pkt 4). Handoff i plik `handoffs/Tnn/` (contract/fixture/evidence) **nie są** warunkiem commitu — piszemy je tylko na osobną prośbę (AGENTS.md pkt 6).
- Status karty aktualizuje się w `docs/contexts/Tnn.json` (pole `status`), nie w pliku handoffu.
- **Bez push/PR** bez osobnej prośby.
- **Pauza** (`pause`, `stop`): wpisz w ten ledger wynik `git status --short` i zacommituj tylko ledger. Pliki karty zostają niezacommitowane, dopóki required checks nie są zielone. Status nie przechodzi na `done`.

## Kolejka (algorytm)

1. `reconcile`: `docs/contexts/Tnn.json` (`status`) vs `docs/TASK-MANIFEST.json`; `handoffs/Tnn/` nie jest źródłem statusu.
2. Następna karta: deps z `docs/TASK-MANIFEST.json` spełnione, status ≠ `done`, sensowny priorytet (odblokowanie E0, potem manifest).
3. Bramki przed subagentem:
   - **Stub.** Karta, która zastępuje dotychczasową komendę albo stub, ma w `allowedPaths` test konsumenta z tą asercją. Brak tej ścieżki: nie uruchamiaj subagenta. BLOCKED kończy się decyzją `Dodać <ścieżka> (asercja <nazwa>) do allowedPaths tej karty? tak/nie`.
   - **Kwalifikacja.** Gdy każdy required check ma `command: null`, pakiet musi nazywać komendę próby. Brak komendy, hosta albo fixture: nie uruchamiaj subagenta, status zostaje `planned`, BLOCKED nazywa ten brak.
4. Subagent dostaje: `docs/tasks/Tnn.md`, `docs/contexts/Tnn.json`, aktywny packet, allowed paths, checks; **nie** dziedziczy historii czatu; nie pisze handoffu.
5. Po subagencie: uruchom checks z manifestu. Zielone: ustaw `status` w `docs/contexts/Tnn.json`, dopisz wiersz tego ledgera, jeden commit (kod + status + ledger), następna karta.
6. **BLOCKED** kończy się jedną decyzją tak/nie oraz ścieżką albo brakiem, który ją odblokowuje. Odpowiedź inna niż tak/nie powtarza tę decyzję i nie daje zapisu poza `allowedPaths`.

## Stan

| Pole | Wartość |
|------|---------|
| Ostatnia aktualizacja | 2026-11-15 |
| Commit po karcie | **tak** (potwierdzone przez użytkownika) |
| Aktywna karta | **brak** (kolejka pusta) |
| Ostatni commit task | ten commit (T58) |
| Notatki reconcile | T58 `done` przez ręczną akceptację właściciela 2026-11-15. Próba nie uruchomiona; `command` pozostaje `null`. Po tym wpisie każdy `docs/contexts/Tnn.json` ma status `done`. |

## Historia (append)

<!-- wpisy: data | Tnn | stage | commit | checks | next -->
2026-10-11 | T11 | T11.1 | e223d55 | T11:check:1 exit 0, T11:check:2 exit 0 | T18
2026-10-11 | T18 | T18.1 | 6037c1e + c605df2 | T18:check:1 exit 0, T18:check:2 exit 0 | T20
2026-10-11 | T20 | T20.1 | ten commit | T20:check:1 exit 0, T20:check:2 exit 0, T20:check:3 exit 0 | review T20; T21 after T19/T63
2026-10-19 | T15 | T15.1 | 60ec505 | T15:check:1 exit 0, T15:check:2 exit 0 | T16
2026-10-19 | T16 | T16.1 | f1ddfc4 | T16:check:1 exit 0, T16:check:2 exit 0 | T17
2026-10-19 | T17 | T17.1 | b8b7a39 | T17:check:1 exit 0, T17:check:2 exit 0 | T19 blocked on T63
2026-10-25 | T61 | T61.1 | 6fedc80 | T61:check:1 exit 0, T61:check:2 exit 0 | T12
2026-10-25 | T12 | T12.1 | 0273fc7 | T12:check:1 exit 0, T12:check:2 exit 0 | T13
2026-10-25 | T13 | T13.1 | d4f5ad2 | T13:check:1 exit 0, T13:check:2 exit 0 | T14/T02 → T59
2026-10-25 | T02 | T02.3 | e84677a | T02:qualification (evidence manifest) | T14
2026-10-25 | T14 | T14.2 | 3919af4 | T14:check:1 exit 0, T14:check:2 exit 0 | T59
2026-10-25 | T59 | T59.1 | f53eda5 | T59:check:1–3 exit 0 | T63
2026-10-25 | T63 | T63.2 | 67400d6 | T63:check:1 exit 0, T63:check:2 exit 0 | T19
2026-10-25 | T19 | T19.1 | f1cf8dc | T19:check:1 exit 0, T19:check:2 exit 0 | T20 review
2026-10-25 | T20 | T20.1 | c3bc9fa | T20:check:1–3 exit 0 | T21
2026-10-25 | T21 | T21.1 | 899bb17 | T21:check:1 exit 0, T21:check:2 exit 0 | T07 reconcile
2026-10-25 | T07 | T07.1 | b5e12eb | T07:check:1 exit 0, T07:check:2 exit 0 | T62
2026-10-25 | T62 | T62.1 | 7051e3e | T62:check:1 exit 0, T62:check:2 exit 0 | T28
2026-10-25 | T28 | T28.1 | 179a1ce | T28:check:1 exit 0, T28:check:2 exit 0, T28:check:3 exit 0 | T66
2026-10-28 | T66 | T66.1 | 096f3ba | T66:check:1 exit 0, T66:check:2 exit 0, T66:check:3 exit 0 | T67
2026-10-28 | T67 | T67.1 | 9f90fda | T67:check:1 exit 0, T67:check:2 exit 0, T67:check:3 exit 0 | T22
2026-10-29 | T22 | T22.1 | 87742c6 | T22:check:1 exit 0, T22:check:2 exit 0 | T23
2026-10-29 | T23 | T23.1 | ffc06ac | T23:check:1 exit 0, T23:check:2 exit 0 | T68
2026-10-29 | T68 | T68.1 | d7ef4f9 | T68 stage TestT68Stage1 exit 0; T68:check:1 pending; T68:check:2 pending | T68.2
2026-10-29 | T68 | T68.2 | 7a89532 | TestT68Stage2 exit 0; T68:check:1 pending; T68:check:2 pending | T68.3
2026-10-29 | T68 | T68.3 | 34b3973 | TestT68Stage3 exit 0; T68:check:1 exit 0; T68:check:2 exit 0 | T25
2026-10-29 | T25 | T25.1 | 61cbd6f | T25:check:1 exit 0; T25:check:2 exit 0; T25:check:3 exit 0 | T26
2026-10-29 | T26 | T26.1 | 9494fb4 | T26:check:1 exit 0; T26:check:2 exit 0 | T29
2026-10-29 | T29 | T29.1 | 7c7a288 | T29:check:1 exit 0; T29:check:2 exit 0; T29:check:3 exit 0 | T27
2026-10-29 | T27 | T27.1 | ad09f7d | T27:check:1 exit 0; T27:check:2 exit 0 | T30
2026-10-29 | T30 | T30.1 | ebf6c84 | T30:check:1 exit 0; T30:check:2 exit 0 | T31
2026-10-29 | T31 | T31.1 | 52fc412 | T31:check:1 exit 0; T31:check:2 exit 0 | T32
2026-10-29 | T32 | T32.1 | — | T32:check:1 pending; T32:check:2 pending | BLOCKED: brak typu wizyty w agregacie
2026-10-29 | T62 | T62.1 | f6117f6 | T62:check:1 exit 0; T62:check:2 exit 0 | typy wizyt w tym samym commicie co T32
2026-10-29 | T32 | T32.1 | f6117f6 | T32:check:1 exit 0; T32:check:2 exit 0 | T33
2026-10-29 | T33 | T33.1 | 2ad8d69 | T33:check:1 exit 0; T33:check:2 exit 0 | T64
2026-10-29 | T64 | T64.1+2 | 9ad9193 | T64:check:1 exit 0; T64:check:2 exit 0; T64:check:3 exit 0 | T34
2026-10-29 | T34 | T34.1 | af04b9c | T34:check:1 exit 0; T34:check:2 exit 0; T34:check:3 exit 0 | T35
2026-10-29 | T35 | T35.1 | 18e2cea | T35:check:1 exit 0; T35:check:2 exit 0 | T28 sqlite feedback
2026-10-29 | T28 | T28.1 | d258a62 | T28:check:1–3 exit 0 | T36
2026-10-29 | T36 | T36.1 | 81633c8 | T36:check:1 exit 0; T36:check:2 exit 0 | T37
2026-11-01 | T37 | T37.1 | f7b01b0 | T37:check:1 exit 0; T37:check:2 exit 0 | T69
2026-11-01 | T69 | T69.1 | 90cab20 | T69:check:1 exit 0; T69:check:2 exit 0 | T65.1
2026-11-01 | T65 | T65.1 | 13b1eee | TestT65Stage1 exit 0; T65:check:1 pending; T65:check:2 pending; T65:check:3 pending | T65.2
2026-11-01 | T65 | T65.2 | cef16ee | TestT65Stage2 exit 0; TestT65Stage1 exit 0; T65:check:1 pending; T65:check:2 pending; T65:check:3 pending | T65.3
2026-11-01 | T65 | T65.3 | 5aba104 | TestT65Stage3 exit 0; T65:check:1 exit 0; T65:check:2 exit 0; T65:check:3 exit 0 | T38
2026-11-01 | T38 | T38.1 | 765efab | T38:check:1 exit 0; T38:check:2 exit 0 | T39
2026-11-01 | T39 | T39.1 | 0633f52 | T39:check:1 exit 0; T39:check:2 exit 0; T39:check:3 exit 0 | T45
2026-11-01 | — | pauza | 10674de | T45 przerwane przed checkiem | T45.1
2026-11-03 | T45 | T45.1 | 009cbcf | T45:check:1 exit 0; T45:check:2 exit 0 | T46
2026-11-03 | T46 | T46.1 | 40b470e | T46:check:1 exit 0; T46:check:2 exit 0; T46:check:3 exit 0; TestCLI exit 0 | T47
2026-11-03 | T47 | T47.1 | 535166c | T47:check:1 exit 0; T47:check:2 exit 0 | T48
2026-11-06 | T50 | T50.1 | 1d54268 | T50:check:1 exit 0; T50:check:2 exit 0 | T70
2026-11-06 | T70 | T70.1 | 97c7613 | TestKeyRouting/global exit 0; T70:check:1 pending; T70:check:2 exit 0 | T70.2
2026-11-06 | T70 | T70.2 | 622ef25 | TestKeyRouting/scopes exit 0; T70:check:1 pending; T70:check:2 exit 0 | T70.3
2026-11-06 | T70 | T70.3 | 6765ce5 | TestHelp exit 0; T70:check:1 exit 0; T70:check:2 exit 0 | T40
2026-11-06 | T40 | T40.1 | 94ff75d | T40:check:1 exit 0; T40:check:2 exit 0 | T41
2026-11-06 | T41 | T41.1 | ten commit | T41:check:1 exit 0; T41:check:2 exit 0 | T42
2026-11-06 | T42 | T42.1+2+3 | ten commit | T42:check:1 exit 0; T42:check:2 exit 0 | T43
2026-11-06 | T43 | T43.1 | ten commit | T43:check:1 exit 0; T43:check:2 exit 0 | T44
2026-11-06 | T44 | T44.1+2 | ten commit | T44:check:1 exit 0; T44:check:2 exit 0 | T49
2026-11-06 | T49 | T49.1+2 | ten commit | T49:check:1 exit 0; T49:check:2 exit 0; T49:check:3 exit 0; T49:check:4 exit 0 | BLOCKED T51
2026-11-06 | T48 | manual | fed07d0 | T48:qualification akceptacja ręczna, próba nieuruchomiona | T51
2026-11-06 | T51 | manual | ten commit | T51:qualification akceptacja ręczna, próba nieuruchomiona | T53
2026-11-08 | T53 | T53.1 | ten commit | T53:check:1 exit 0; T53:check:2 exit 0 | T54
2026-11-08 | T54 | T54.1 | ten commit | T54:check:1 exit 0; T54:check:2 exit 0 | T55
2026-11-08 | T55 | T55.1+2+3 | ten commit | T55:check:1 exit 0; T55:check:2 exit 0 | T56
2026-11-08 | T56 | T56.1+2 | ten commit | T56:check:1 exit 0; T56:check:2 exit 0 | BLOCKED T57
2026-11-08 | T57 | manual | ten commit | T57:qualification akceptacja ręczna, próba nieuruchomiona | BLOCKED T60
2026-11-15 | T60 | manual | ten commit | T60:qualification akceptacja ręczna, próba nieuruchomiona | BLOCKED T52
2026-11-15 | T52 | manual | ten commit | T52:qualification akceptacja ręczna, próba nieuruchomiona | BLOCKED T58
2026-11-15 | T58 | manual | ten commit | T58:qualification akceptacja ręczna, próba nieuruchomiona | kolejka pusta

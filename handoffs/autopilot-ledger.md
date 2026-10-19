# Autopilot ledger (koordynator)

Tryb: użytkownik mówi **„pracuj”** → kolejka kart liniowo, **jeden subagent na kartę/etap**, cisza między kartami, kontakt tylko przy **BLOCKED**.

## Polityka commitów

- **Każda ukończona karta (task)** kończy się **jednym commitem** na bieżącej gałęzi (pre-commit hooki bez `--no-verify`).
- Commit tylko gdy required checks karty są zielone i handoff/evidence zgodne z kartą.
- **Bez push/PR** bez osobnej prośby.

## Kolejka (algorytm)

1. `reconcile`: kod + `handoffs/Tnn/` vs `docs/contexts/Tnn.json` (statusy mogą być nieaktualne).
2. Następna karta: deps z `docs/TASK-MANIFEST.json` spełnione, status ≠ `done`, sensowny priorytet (odblokowanie E0, potem manifest).
3. Subagent dostaje: `docs/tasks/Tnn.md`, `docs/contexts/Tnn.json`, aktywny packet, allowed paths, checks; **nie** dziedziczy historii czatu.
4. Po subagenicie: uruchom checks z manifestu, zaktualizuj ten plik, commit, następna karta.

## Stan

| Pole | Wartość |
|------|---------|
| Ostatnia aktualizacja | 2026-10-19 |
| Commit po karcie | **tak** (potwierdzone przez użytkownika) |
| Aktywna karta | **BLOCKED** T19 (T63) |
| Ostatni commit task | b8b7a39 T17 |
| Notatki reconcile | T15–T17 done z handoffami. T18 done. T19/T63/T21 w kolejce po odblokowaniu. T20 ready_for_review. |

## Historia (append)

<!-- wpisy: data | Tnn | stage | commit | checks | next -->
2026-10-11 | T11 | T11.1 | e223d55 | T11:check:1 exit 0, T11:check:2 exit 0 | T18
2026-10-11 | T18 | T18.1 | 6037c1e + c605df2 | T18:check:1 exit 0, T18:check:2 exit 0 | T20
2026-10-11 | T20 | T20.1 | ten commit | T20:check:1 exit 0, T20:check:2 exit 0, T20:check:3 exit 0 | review T20; T21 after T19/T63
2026-10-19 | T15 | T15.1 | 60ec505 | T15:check:1 exit 0, T15:check:2 exit 0 | T16
2026-10-19 | T16 | T16.1 | f1ddfc4 | T16:check:1 exit 0, T16:check:2 exit 0 | T17
2026-10-19 | T17 | T17.1 | b8b7a39 | T17:check:1 exit 0, T17:check:2 exit 0 | T19 blocked on T63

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
| Ostatnia aktualizacja | 2026-10-11 |
| Commit po karcie | **tak** (potwierdzone przez użytkownika) |
| Aktywna karta | T18 ready_for_review |
| Ostatni commit task | e223d55 T11; T18 w następnym commicie implementacji |
| Notatki reconcile | Kolejka od T11. T11 `done` (e223d55). T18 checki zielone, review pending. T15–T17 blokuje T59. |

## Historia (append)

<!-- wpisy: data | Tnn | stage | commit | checks | next -->
2026-10-11 | T11 | T11.1 | e223d55 | T11:check:1 exit 0, T11:check:2 exit 0 | T18
2026-10-11 | T18 | T18.1 | ten commit | T18:check:1 exit 0, T18:check:2 exit 0 | independent review T18

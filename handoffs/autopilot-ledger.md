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
| Aktywna karta | — |
| Ostatni commit task | — |
| Notatki reconcile | T04,T05,T09 `done` w kontekście; T03,T10,T11 `ready_for_review`; T01 `planned` mimo artefaktów — do domknięcia przy pierwszym `pracuj`. `go test ./...` OK. |

## Historia (append)

<!-- wpisy: data | Tnn | stage | commit | checks | next -->

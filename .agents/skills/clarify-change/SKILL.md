# clarify-change

## Trigger
Nieznany cel lub sprzeczne wymagania w karcie, kontrakcie albo review.

## Required input
- Aktywna karta i manifest kontekstu (tylko pola dozwolone etapem).
- Wskazane źródła decyzji: fragment PRD, ADR, komentarz review.

## Steps
1. Wypisz sprzeczności i brakujące decyzje jako jawne luki.
2. Oznacz każdą lukę jako unknown; nie dopisuj intentu produktu.
3. Sformułuj pytania do właściciela zakresu z odnośnikami do plików.
4. Zapisz krótki decision note w dozwolonych ścieżkach lub checkpoint.

## Output
Decision note: lista luk, pytania, status unknown/partial/stale.

## Completion
Wszystkie luki wymienione; brak wymyślonego intent.

## Stop
Przekaż dalej dopiero gdy cel i AC są jednoznaczne albo jawnie odroczone.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

# write-review-spec

## Trigger
Nowe wymaganie produktowe lub zmiana zakresu wymaga spisania FR/AC.

## Required input
- Brief od PO lub użytkownika.
- Aktywny rozdział PRD i słownik terminów używanych w briefie.

## Steps
1. Zmapuj brief na wymagania funkcjonalne (FR) z identyfikatorami.
2. Dla każdego FR zapisz acceptance criteria sprawdzalne testem lub dowodem.
3. Oznacz unknown/partial tam, gdzie brak decyzji.
4. Zapisz AC w dozwolonych ścieżkach docs bez kopiowania całego PRD.

## Output
Spec review: FR/AC z traceability do źródeł.

## Completion
Każde AC jest sprawdzalne; brak niejawnych założeń.

## Stop
Nie przechodź do implement-task bez gotowych AC dla aktywnego zakresu.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

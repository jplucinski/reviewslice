# review-diff

## Trigger
Zadanie przekazane do review (Security Reviewer lub Independent Reviewer).

## Required input
- Spec/AC karty i publiczny diff.
- Manifest allowedPaths i wykonane checks z dowodem.

## Steps
1. Sprawdź zgodność diffu ze spec i AC (osobno od jakości kodu).
2. Sprawdź granice modułów, import cycles i map[string]any w domenie.
3. Zweryfikuj, że checks nie są wymyślone — exit code i komenda się zgadzają.
4. Zapisz uwagi jako actionable items z odnośnikami do plików.

## Output
Review notes: zgodność spec, jakość kodu, blokery.

## Completion
Osobno oceniona zgodność spec i jakość; brak cichego scope creep.

## Stop
Reviewer read-only: brak write poza grantem daje tool_rejected, nie „naprawię sam”.

## Links
- [GO-EXECUTION](../../../docs/GO-EXECUTION.md), [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

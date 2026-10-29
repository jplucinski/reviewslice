# implement-task

## Trigger
Task ready, wybrana rola wykonawcza i manifest z allowedPaths.

## Required input
- Karta `docs/tasks/Tnn.md`, manifest `docs/contexts/Tnn.json` (allowedPaths, requiredChecks).
- Kontrakt producenta: sygnatury typów + jeden fixture.

## Steps
1. Przeczytaj packet aktywnego etapu i wymagany kontrakt; nie ładuj pełnych kart producentów.
2. Zmieniaj tylko pliki z allowedPaths; interfejs definiuje konsument.
3. Uruchom check etapu lub requiredChecks; napraw do exit 0.
4. Zapisz dowód wykonania (exit code, komenda) bez fałszywego PASS.

## Output
Diff w grantach, wykonane checks, krótki checkpoint.

## Completion
AC etapu spełnione; wszystkie wymagane checks z tego revision PASS.

## Stop
Przy brakującym typie lub blockerze zatrzymaj się i nazwij brak.

## Links
- [GO-EXECUTION](../../../docs/GO-EXECUTION.md), [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

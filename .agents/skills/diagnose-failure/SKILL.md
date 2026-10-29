# diagnose-failure

## Trigger
Check jest czerwony (exit != 0) lub test regresji nie przechodzi.

## Required input
- Komenda check, pełny log błędu i revision tree.
- Minimalny repro (jeden test, jeden fixture).

## Steps
1. Odtwórz failure lokalnie tą samą komendą co w manifeście.
2. Zawęź przyczynę do pliku/symbolu; unikaj spekulacji bez logu.
3. Zaproponuj minimalną poprawkę w allowedPaths.
4. Uruchom check ponownie i potwierdź brak regresji.

## Output
Root cause, fix diff, powtórzony check z exit 0.

## Completion
Przyczyna nazwana; regresja po poprawce zniknęła.

## Stop
Nie oznaczaj PASS bez uruchomienia checku; brak telemetrii to pending, nie sukces.

## Links
- [GO-EXECUTION](../../../docs/GO-EXECUTION.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu (wzór [tdd](https://github.com/mattpocock/skills/blob/main/skills/engineering/tdd/SKILL.md))
- [references/contracts.md](references/contracts.md)

# verify-contract

## Trigger
Zmiana publicznego portu Go lub kontraktu konsumowany przez inną kartę.

## Required input
- Diff zmiany i lista konsumentów z `context-flow.json` / manifestu.
- Sygnatury przed/po i wersja kontraktu.

## Steps
1. Wypisz zmienione symbole publiczne i pola typów.
2. Sprawdź każdego konsumenta pod kątem compatible/breaking.
3. Zaplanuj migrację lub nową wersję exportu (`Tnn:contract`).
4. Uruchom testy konsumentów dotkniętego portu.

## Output
Raport zgodności: compatible/breaking, lista konsumentów, plan migracji.

## Completion
Zgodność i migracja sprawdzone; breaking change jawny w handoff.

## Stop
Nie merge bez zaktualizowanych konsumentów lub jawnej wersji kontraktu.

## Links
- [GO-EXECUTION](../../../docs/GO-EXECUTION.md), [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

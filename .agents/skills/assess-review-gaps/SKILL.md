# assess-review-gaps

## Trigger
Graf lub polityka review zmieniła coverage albo gaps.

## Required input
- Engine coverage output i aktywna ReviewPolicy.
- Policy gaps/coverage-gaps.

## Steps
1. Załaduj tylko ten skill i prompt assess-review-gaps.
2. Wypisz mianownik coverage i wyjątki polityki.
3. Nie maskuj brakujących wymagań jako PASSED.
4. Zwróć gaps zgodnie ze schema.
5. Renderer deterministycznie formatuje wynik.

## Output
Gap summary dla UI/report.

## Completion
Mianownik i wyjątki są widoczne w output.

## Stop
Nie zastępuj decyzji człowieka.

## Links
- Prompt: [assess-review-gaps.md](../../../runtime/prompts/assess-review-gaps.md)
- Schema: [assess-review-gaps.json](../../../runtime/schemas/assess-review-gaps.json)
- [references/runtime-contracts.md](references/runtime-contracts.md)

# extract-facts

## Trigger
ContextPackage gotowy do ekstrakcji faktów.

## Required input
- ContextPackage ze snapshot i source slices.
- Schema extract-facts v1.

## Steps
1. Czytaj tylko ten skill i przypięty prompt/schema.
2. Dla każdego faktu wymagaj source ref lub unknown.
3. Nie dodawaj HUMAN provenance ani PASSED evidence.
4. Zwróć FactBatch zgodny ze schema.
5. Walidator odrzuca brakujące refs przed interpretacją.

## Output
FactBatch z refs lub unknown.

## Completion
Wszystkie fakty mają refs albo są oznaczone unknown.

## Stop
Nie interpretuj zamiast ekstrahować.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md)
- Prompt: [extract-facts.md](../../../runtime/prompts/extract-facts.md)
- Schema: [extract-facts.json](../../../runtime/schemas/extract-facts.json)
- [references/runtime-contracts.md](references/runtime-contracts.md)

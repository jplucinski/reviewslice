# interpret-change

## Trigger
Fakty zwalidowane; znany lens analizy.

## Required input
- Validated FactBatch i lens (behavior/contracts/data).
- Prompt i schema wybrane przez RouteRuntime.

## Steps
1. Załaduj tylko interpret prompt dla lens; pomiń inne skills.
2. Buduj GraphFragment z dowodami lub hipotezą.
3. Nie przyznawaj HUMAN/PASSED w payloadzie odpowiedzi.
4. Oddziel behavior, impact i questions.
5. Przekaż fragment do Merge po ValidateStructure.

## Output
GraphFragment gotowy do merge.

## Completion
Ważne claims mają dowód lub hipotezę; schema strict.

## Stop
Przy sprzeczności zachowaj oba claims z contradicts w merge.

## Links
- [GO-EXECUTION](../../../docs/GO-EXECUTION.md)
- Schema: [interpret-change.json](../../../runtime/schemas/interpret-change.json)
- [references/runtime-contracts.md](references/runtime-contracts.md)

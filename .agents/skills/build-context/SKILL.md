# build-context

## Trigger
Nowy AnalysisTask wymaga pakietu kontekstu runtime.

## Required input
- Task, snapshot, source catalog i budżet okna modelu.
- Polityka read-only; brak execution manifestu bez osobnego trybu.

## Steps
1. Wybierz ścieżki i fakty zgodnie z lens i limitem code cap.
2. Policz tokeny host/spec/code/historia; zapisz omissions.
3. Nie ładuj pozostałych runtime skills — tylko ten plik SKILL.
4. Zbuduj manifest pakietu przed requestem do modelu.
5. Odmów, gdy brakuje output reserve lub type closure.

## Output
Context manifest: plan, token breakdown, jawne omissions.

## Completion
Budżet i omissions są jawne; brak cichego truncate.

## Stop
Nie wysyłaj requestu bez kompletnego manifestu i schemaVersion.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Prompt: [build-context.md](../../../runtime/prompts/build-context.md)
- Schema: [build-context.json](../../../runtime/schemas/build-context.json)
- [references/runtime-contracts.md](references/runtime-contracts.md)

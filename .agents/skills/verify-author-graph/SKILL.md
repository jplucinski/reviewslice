# verify-author-graph

## Trigger
Import grafu autora coding agenta.

## Required input
- Proposed review.Graph i aktualny source catalog/snapshot.
- Policy author-graph.

## Steps
1. RouteRuntime wybiera ten skill zamiast interpretacji.
2. Porównaj claims z rzeczywistym snapshotem.
3. Oznacz verified/rejected/unresolved; nie podnoś coverage automatycznie.
4. Zablokuj HUMAN/PASSED z payloadu autora.
5. Zwróć raport weryfikacji do silnika.

## Output
VerificationReport z różnicami względem snapshot.

## Completion
Wynik autora nie zwiększa coverage bez dowodu.

## Stop
Nie merge bez niezależnej weryfikacji krytycznych claims.

## Links
- Prompt: [verify-author-graph.md](../../../runtime/prompts/verify-author-graph.md)
- Schema: [verify-author-graph.json](../../../runtime/schemas/verify-author-graph.json)
- [references/runtime-contracts.md](references/runtime-contracts.md)

# handoff-task

## Trigger
Zmiana kontekstu, checkpoint etapu albo przekazanie pracy innemu agentowi.

## Required input
- Bieżący status karty, wykonane checks z exit code.
- Snapshot revision/tree hash i lista changed files.

## Steps
1. Zbierz handoff wg HANDOFF-CONTRACT (bez całej rozmowy).
2. Wypisz nextAction, unresolvedItems i checkpointId (≤250 tokenów).
3. Dołącz contractRefs, fixture ID/hash i evidence URI checks.
4. Oznacz parent in_progress dopóki nie wszystkie etapy done.

## Output
Handoff record odtwarzalny w nowej sesji.

## Completion
Next step i checks odtwarzalne; snapshot zweryfikowany przed wznowieniem.

## Stop
Nie przekazuj chain-of-thought ani pełnych logów narzędzi.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu (wzór [handoff](https://github.com/mattpocock/skills/blob/main/skills/productivity/handoff/SKILL.md))
- [references/contracts.md](references/contracts.md)

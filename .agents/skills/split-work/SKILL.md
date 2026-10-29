# split-work

## Trigger
Zadanie nie mieści się w pakiecie małego kontekstu albo przekracza limit etapu.

## Required input
- Spec lub karta rodzica z AC i blockerami.
- Profil kontekstu (`dev16k`) i szacunek tokenów pakietu.

## Steps
1. Wyodrębnij niezależne przekroje funkcjonalne z jawnych zależności.
2. Przypisz każdemu slice blocker i eksport kontraktu.
3. Sprawdź, że każdy slice ma własny gate test/check.
4. Zapisz task graph w docs/tasks bez duplikowania pełnych kontraktów.

## Output
Task graph: małe karty Tnn z blockerami i portami.

## Completion
Każdy slice jest wykonalny w jednym pakiecie; zależności jawne.

## Stop
Nie implementuj slice, który nadal wymaga pełnej karty producenta w kontekście.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [CONTEXT-PROTOCOL](../../../docs/CONTEXT-PROTOCOL.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu (wzór [to-tickets](https://github.com/mattpocock/skills/blob/main/skills/engineering/to-tickets/SKILL.md))
- [references/contracts.md](references/contracts.md)

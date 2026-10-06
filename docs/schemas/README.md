# Schematy transferu i kontekstu

- context-plan.schema.json: statyczny plan ładowania jednej karty, bez fikcyjnego completion.
- task-handoff.schema.json: status/snapshot/artifact refs/checks/acceptance producenta.
- artifact-index.schema.json: kontrakt, fixture i evidence payload pod wskazanym URI.

T03 używa JSON Schema2020-12 oraz semantic validation z HANDOFF-CONTRACT §4. Schemat nie dowodzi istnienia pliku, zgodności hash ani kompletności checks. URI są repo-relative; locator wskazujący poza dozwolony root jest odrzucony. Pole requires nie dodaje uprawnień.

Przykład planned w examples/ jest celowo bez gotowych artefaktów. Indeksy available powstają dopiero podczas implementacji. Testowe syntetyczne rekordy walidatora nie są dowodami ukończenia produktu.

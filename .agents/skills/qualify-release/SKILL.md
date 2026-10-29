# qualify-release

## Trigger
Release candidate gotowy do bramki QA i operacji.

## Required input
- Manifest buildu, wykonane QA checks i evidence Tnn.
- Runbook migracji i lista targetów (Homebrew/Scoop/CGO).

## Steps
1. Sprawdź wszystkie bramki QA z planu i requiredChecks kart blockerów.
2. Zweryfikuj brak breaking change bez migracji w publicznych portach.
3. Potwierdź artefakty instalacji i wersje schematów runtime/harness.
4. Zapisz release report ze statusem każdej bramki (PASS/pending/blocked).

## Output
Release report: bramki, evidence URI, decyzja ship/hold.

## Completion
Wszystkie wymagane bramki spełnione lub jawnie odroczone.

## Stop
Nie ship bez dowodu checks na tym samym revision co kandydat.

## Links
- [HANDOFF-CONTRACT](../../../docs/HANDOFF-CONTRACT.md), [GO-EXECUTION](../../../docs/GO-EXECUTION.md)
- Provenance: [SOURCES.md](../../../docs/SOURCES.md) § Inspiracje harnessu
- [references/contracts.md](references/contracts.md)

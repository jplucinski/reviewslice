# Dokumentacja Change Graph

Indeks dokumentacji produktu, architektury, kontraktów, review-by-exception oraz archiwum planowania kart `T01–T70`.

## Przewodniki produktu
- [README projektu](../README.md) — szybki start, demo, komendy CLI, zmienne modelu, budowa i struktura repozytorium.
- [Review by Exception](REVIEW-BY-EXCEPTION.md) — chronione artefakty, autoryzowane klasy zmian, 3 wymiary niezależności dowodów, `ProofBundle`, `changegraph ci`, `audit` i `digest`.
- [PRD](PRD.md) — problem, zakres lokalnego narzędzia, wymagania `FR01–FR26`, `NFR01–NFR08`, semantyka coverage i warunki gotowości do wydania (§12).
- [Projekt klawiatury](KEYBINDINGS.md) — pełna mapa skrótów i fallback bez Alt/myszy.

## Architektura i kontrakty
- [Architektura i kontrakty](CONTRACTS.md) — granice modułów, cykl życia sesji i komendy.
- [Projekt Go](GO-DESIGN.md) oraz [Kontrakty wykonawcze Go](GO-EXECUTION.md) — idiomy, pojedynczy moduł, SQLite/worker, OpenRouter, MCP i CGO/Tree-sitter.
- [Przepływ danych](DATA-FLOW.md) — rozdział kontraktów od dowodów i bramek.
- [Gramatyka CGL](cgl/grammar.md) oraz [Schematy JSON](schemas/) — język polityk i kanoniczny IR.
- [Słownik](GLOSSARY.md) — terminologia domenowa.

## Specyfikacje i plany rozwojowe (`docs/superpowers/`)
Najnowsze cięcia ponad bazowy manifest `T01–T70`:
- [Przegląd od opisu do diffa](superpowers/specs/2026-11-16-review-walk-design.md)
- [Token i model OpenRouter przy starcie TUI](superpowers/specs/2026-11-17-openrouter-setup-design.md)
- [Jedna komenda review](superpowers/specs/2026-11-24-one-command-design.md)
- [Ekran review przed/po](superpowers/specs/2026-11-25-review-screen-design.md)
- Plany wdrożenia *Review by Exception* (`2026-12-07`, zaimplementowane):
  1. [Protected Artifacts & Execution Independence](superpowers/plans/2026-12-07-protected-artifacts-and-execution-independence.md)
  2. [Authorized Classes & Triage](superpowers/plans/2026-12-07-authorized-classes-and-triage.md)
  3. [Evidence Independence & Adequacy](superpowers/plans/2026-12-07-evidence-independence-and-adequacy.md)
  4. [Exception-First Review Screen](superpowers/plans/2026-12-07-exception-first-review-screen.md)
  5. [Proof-Carrying Evidence Bundle](superpowers/plans/2026-12-07-proof-carrying-evidence-bundle.md)
  6. [Post-Merge Audit & Behavioral Digest](superpowers/plans/2026-12-07-post-merge-audit-and-behavioral-digest.md)

## QA i kwalifikacje
- [Plan QA](QA-PLAN.md) — katalog `Q01–Q70`, krytyczne scenariusze Given/When/Then, wydajność i bramki wydania.
- [Raporty kwalifikacji](qualification/) — zapisy kwalifikacji (`T02`, `T48`, `T52`, `T57`, `T58`, `T60`) i stan bramek wydaniowych.
- [Powiązania FR → task → QA](TRACEABILITY.md) oraz [Zamknięcie review](REVIEW-RESOLUTION.md).

## Archiwum planowania kart (`T01–T70`) i harness
Wszystkie 70 kart z bazowego manifestu mają status `done` (patrz [autopilot-ledger](../handoffs/autopilot-ledger.md)). Materiały planistyczne pozostają jako dokumentacja referencyjna:
- [Plan implementacji](IMPLEMENTATION-PLAN.md) i [TASK-MANIFEST.json](TASK-MANIFEST.json)
- [Harness i role](HARNESS.md), [Protokół kontekstu](CONTEXT-PROTOCOL.md), [Audyt kontekstu](CONTEXT-AUDIT.md), [Kontrakt handoffu](HANDOFF-CONTRACT.md)
- [Źródła i ograniczenia odczytu](SOURCES.md)
- Zasady pracy agentów: [AGENTS.md](../AGENTS.md)

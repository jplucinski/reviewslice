# Architektura i kontrakty dla wykonawców
Wersja propozycji 1.0. To projekt interfejsów przyszłego repozytorium, nie deklaracja istniejącego kodu. Zmiana publicznego kontraktu wymaga ADR i aktualizacji konsumentów.

## 1. Moduły i przepływ
```mermaid
flowchart LR
 Git --> Collector
 Definition[CGL + policy] --> Compiler
 Collector --> Facts
 Facts --> Interpretation
 Compiler --> Validator
 Interpretation --> Validator
 Validator --> Engine
 Engine --> Store[SQLite + artefakty]
 Engine --> Presentation[View Model]
 Presentation --> CLI
 Presentation --> TUI
 Presentation --> Agent[MCP + tekst]
 TUI --> Commands
 Agent --> Commands
 Commands --> Engine
```

Jeden moduł Go; granice pakietów: [GO-DESIGN](GO-DESIGN.md) §1–2. C1–C10 są dokumentowanymi kontraktami, nie wspólnym pakietem contracts. Typy mają właścicieli; domain nie importuje SDK LLM, SQLite ani TUI.

Worker posiada SQLite i realizuje transakcje. TUI/CLI/MCP łączą się z lokalnym API zabezpieczonym tokenem procesu. Domyślnie loopback na losowym porcie; token przekazywany przez plik z uprawnieniami bieżącego użytkownika, nigdy w argumentach/logach. Żaden endpoint nie nasłuchuje na wszystkich interfejsach. MCP stdio tłumaczy wywołania na porty aplikacyjne, stdout zawiera wyłącznie protokół.

## 2. Model C1
Typy definiuje T05/T06. IDs są stabilne w obrębie sesji i mapowane między snapshotami poprzez symbol i źródło; rename/niepewne mapowanie nie pozwala automatycznie zachować decyzji.

```text
SnapshotRef(repoId, baseSha, headSha, dirtyContentHash?)
SourceRef(snapshot, side:BASE|HEAD, path, symbolId?, startLine?, endLine?, contentHash)
Node(id, type, subtype?, title, summary, before?, after?, provenance, sourceRefs)
Edge(id, fromId, relation, toId, provenance)
Provenance(authorKind:HUMAN|AGENT|TOOL, authorId, createdAt, runId?, modelId?,
           promptVersion?, schemaVersion, snapshot, status:FACT|INTERPRETATION|HYPOTHESIS|UNKNOWN)
ReviewGraph(schemaVersion, graphId, snapshot, nodes, edges, assessments, completeness)
Assessment(dimension, affected|unaffected|unknown|not_analyzed, rationale, sourceRefs)
Evidence(id, kind, sourceRefs, executionId?, outcome:NOT_RUN|PASSED|FAILED|UNKNOWN|STALE)
ReviewRequirement(id, targetId, dimension, checkType, requiredDepth, applicability, policyVersion)
RequirementResult(requirementId, missing|partial|satisfied|stale|waived, evidenceIds, decisionIds)
HumanDecision(id, targetId, snapshot, verdict, rationale, reviewerId, expectedVersion)
CoverageReport(snapshot, policyVersion, denominator, satisfied, partial, missing, stale,
               waived, byDimension, byCheckType, highRisk, visitedDistinct)
```

Jakość/pewność, severity, confidence i stan review to różne pola. Evidence PASSED wymaga executionId i manifestu wyniku z właściwego snapshotu; znaleziony test pozostaje NOT_RUN. Compatibility check i semantic analysis nie są dowodem, że test został uruchomiony.

Zawsze wymagane assessment: behavior, architecture, data, contracts, integrations, runtime. Security/performance/operations są perspektywami i obowiązkami polityki; runtime zawiera subtype concurrency/transaction/retry/timeout/async/cache/delivery/performance.

## 3. Porty C2–C5
```go
// C2: cgl / definition — czyste funkcje bez zbędnego context
func Parse(text string) (Document, []Diagnostic)
func Compile(doc Document, definition ReviewDefinition) (review.Graph, error)
func Format(graph review.Graph) (string, error)
func Validate(graph review.Graph, sources source.Catalog, policy ReviewPolicy) []Diagnostic
func CompilePolicy(text string) (ReviewPolicy, error)

// C3: source/git oraz source/java — I/O/cancel przez context
func Collect(ctx context.Context, repo string, revisions RevisionRange, options CollectOptions) (source.ChangeSet, error)
func Index(ctx context.Context, changes source.ChangeSet, profile source.LanguageProfile) (source.Catalog, error)
func Resolve(ctx context.Context, catalog source.Catalog) (source.DependencyIndex, error)

// C4: interface zdefiniowany przez konsumenta w internal/analysis
type ModelClient interface {
    Analyze(ctx context.Context, req Request) (Response, error)
}
func BuildContext(ctx context.Context, task Task, catalog source.Catalog, facts source.FactBatch, budget Budget) (ContextPackage, error)
func (s *Service) ExtractFacts(ctx context.Context, pkg ContextPackage) (source.FactBatch, error)
func (s *Service) Interpret(ctx context.Context, facts source.FactBatch, pkg ContextPackage, definition definition.ReviewDefinition) (Fragment, error)
func Merge(current review.Graph, fragments []ValidatedFragment) (MergeResult, error)

// C5: metody *engine.Service — I/O i jawne error
func (s *Service) CreateSession(ctx context.Context, cmd CreateSessionCommand) (Session, error)
func (s *Service) RequestAnalysis(ctx context.Context, cmd RequestAnalysisCommand) (JobRef, error)
func (s *Service) RecordDecision(ctx context.Context, cmd DecisionCommand, actor Actor) (CommandResult, error)
func (s *Service) RecordVisit(ctx context.Context, cmd VisitCommand, actor Actor) (CommandResult, error)
func (s *Service) UpdateSnapshot(ctx context.Context, cmd UpdateSnapshotCommand) (CommandResult, error)
func (s *Service) GetCoverage(ctx context.Context, id SessionID) (CoverageReport, error)
```

Powyższe sygnatury dokumentują granice różnych pakietów, nie jeden kompilowalny plik. Typy należą do właściwej domeny/konsumenta; JSON field names i schemaVersion pozostają kanoniczne niezależnie od nazw Go. Błędy opakowujemy przez %w, rozpoznajemy errors.Is/As i mapujemy na publiczny error code na granicy transportu. Parser zwraca diagnostykę z linią/kolumną. Walidacja semantyczna nie dowodzi prawdziwości całej interpretacji; sprawdza referencje, wymagane pola i dopuszczalność. Reviewer/ewaluator ocenia pozostałą prawdziwość.

## 4. Porty C6–C9
```go
// C6: minimalny store interface należy do internal/engine
type SessionStore interface {
    Commit(ctx context.Context, mutation Mutation) (CommandResult, error)
    Load(ctx context.Context, id SessionID) (SessionAggregate, error)
}
// CheckpointStore i BackupStore są odrębnymi małymi interfejsami konsumentów.
func (s *Store) SaveCheckpoint(ctx context.Context, id JobID, checkpoint Checkpoint) error
func (s *Store) Restore(ctx context.Context, backup BackupRef) (RestoreReport, error)

// C7: presentation — tylko odczyt wymaga context
func (s *Service) GetView(ctx context.Context, query ViewQuery) (ReviewView, error)
func Navigate(state NavigationState, cmd NavigationCommand) (NavigationState, error)
func (s *Service) GetEvidence(ctx context.Context, session SessionID, id EvidenceID) (EvidenceView, error)
func RenderReport(w io.Writer, graph review.Graph, coverage CoverageReport, opts ReportOptions) error

// C8: agent — MCP transport mapuje do tego serwisu
func (s *Service) CallTool(ctx context.Context, call ToolCall, principal AgentPrincipal) (ToolResult, error)
func VerifyAuthorGraph(proposed review.Graph, sources source.Catalog) VerificationReport

// C9: eval
func Evaluate(ctx context.Context, run EvaluationRun, gold GoldDataset) (EvaluationReport, error)
func EvaluateRelease(manifest ReleaseManifest, evidence []TestEvidence) ReleaseReport
```

Listy stronicowane: default 50, max 100, opaque cursor powiązany z graphVersion. Przekroczenie wersji zwraca STALE_CURSOR. RequestAnalysis jest async i zwraca jobId. Każda mutacja posiada commandId i expectedVersion. Powtórzenie commandId z identycznym payloadem zwraca poprzedni wynik; inny payload daje IDEMPOTENCY_CONFLICT. Stale version daje VERSION_CONFLICT. Retention commandId nie krótsza niż historia sesji.

## 5. Operacje CLI i MCP
Executable: changegraph. CLI: init; analyze --base <ref> --head <ref>; open <session>; resume; status; export --format json|cgl|markdown; validate; feedback; backup; restore; doctor; serve; mcp. Exit codes: 0 sukces, 2 wejście/walidacja, 3 policy gaps, 4 błąd providera, 5 konflikt snapshotu/wersji, 6 błąd storage; szczegóły pozostają w JSON error.

MCP: get_overview, list_nodes, get_node, get_evidence, get_coverage, get_job, request_analysis, propose_decision, record_feedback. Agent może proponować decyzję, nigdy zaliczać human_review. Faktyczna decyzja wymaga lokalnego UI/CLI i human Actor. Testy hosta sprawdzają, że host nie może zmienić authorKind w payloadzie.

Każda odpowiedź: schemaVersion, sessionId, graphVersion, snapshot, data, warnings, pagination. Błąd: code, message, retryable, suggestedAction, correlationId. Bez raw stack trace, kodu i sekretów w standardowym błędzie.

### Zakres roundtrip i trust
Metadata obejmuje graphId, snapshot, schemaVersion, completeness i wersję polityki. Review declarations kodują obowiązki i ich aktualne stany, a decision/evidence nodes mają provenance oraz execution manifest references. Dzięki temu eksport pełnej ReviewInstance nie traci stanu, a authoring draft może jawnie pominąć stan review.

Import z agenta jest niezaufany: historyczne HUMAN/PASSED nie są akceptowane wyłącznie z tekstu CGL. Wewnętrzny restore zweryfikowanej kopii używa odrębnego trusted import path. Formatter zachowuje semantykę IR; nie obiecuje identycznych komentarzy ani białych znaków.

### Granica tożsamości człowieka
Actor jest nadawany przez kanał aplikacji, nie z payloadu. Human decision pochodzi z jawnej interakcji TUI lub interaktywnego CLI. AgentPrincipal ma jedynie propose_decision. W lokalnym wydaniu poświadczenie wskazuje kanał i skonfigurowanego użytkownika, a nie kryptograficzny dowód, że klawisze nacisnęła konkretna osoba. Agent z nieograniczonym dostępem do konta OS znajduje się poza gwarancją rozdzielenia tożsamości tego produktu. Centralne role zespołu wymagają uwierzytelniania i osobnej decyzji scope.


## 6. CGL: zamknięta gramatyka authoringu
To propozycja v1, dopracowana w T08 i zamrożona przed T09. Własne keywords wyrażają semantykę; nie kopiujemy wszystkich eksperymentalnych form dawnych rozmów.
```text
document := "cgl" VERSION change
change := "change" ID "{" declaration* "}"
declaration := metadata | node | edge | assessment | review
metadata := "metadata" "{" property* "}"
node := TYPE ID (" : " SUBTYPE)? "{" property* "}"
property := KEY string | KEY enum | KEY "[" value* "]" | KEY "{" property* "}"
edge := ID RELATION ID
assessment := "assess" "{" (DIMENSION STATUS)* "}"
review := "review" ID "{" requirement* "}"
requirement := "require" CHECKTYPE | "depth" DEPTH | "actual" CHECKTYPE REVIEW_STATUS
```

Kompilator mapuje kontekstowe klucze na typowane pola i sprawdza dozwolone właściwości dla typu. V1: strings z escape, listy, before/after summary/flow, source refs ze snapshot side, require i depth. Brak dowolnego wyrażenia, pętli i executable imports. Komentarze dozwolone, formatter nie musi zachować ich pozycji; treść semantyczna zachowana. Nieznany keyword daje diagnostykę zamiast ignorowania.

Relacje kanoniczne: motivates, implements, affects, depends_on, calls, publishes, consumes, requires, constrains, verifies, supports, contradicts, mitigates, raises_question, traces_to. CGL używa zapisu snake_case; stary implements-by/implemented_by jest migrowany jawnie lub odrzucony. Relacja verifies: Evidence → Claim/Invariant/Behavior. implements: Implementation → Behavior. traces_to: SemanticNode → Implementation/SourceEvidence.

## 7. Stany C10
Session: CREATED → COLLECTING → ANALYZING → REVIEWABLE → IN_REVIEW → COMPLETED. FAILED/CANCELLED są widoczne i można wznowić od ostatniego walidowanego checkpointu. PARTIAL jest flagą completeness, nie sukcesem całej analizy.

Job: QUEUED → RUNNING → VALIDATING → SUCCEEDED. Alternatywy RETRY_WAIT/FAILED/CANCELLED/INTERRUPTED. Restart oznacza przerwane RUNNING jako INTERRUPTED i nie zapisuje niezwalidowanego fragmentu.

Po nowym snapshotcie historyczny COMPLETED pozostaje historią; nowa wersja wraca do IN_REVIEW lub ANALYZING z lukami. Completion nie wykonuje merge. Stany i command guards są testowane przez publiczne porty silnika.


## 8. Implementacja OpenRouter — obowiązkowa w pierwszym wydaniu
analysis.ModelClient ma jedną produkcyjną implementację *openrouter.Client i fake zdefiniowany w _test.go. Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) realizuje implicit interface. Composition root workera w cmd/changegraph wstrzykuje klienta OpenRouter; nie tworzymy fabryki dla nieistniejących providerów.

Transport produkcyjny: net/http + encoding/json; wstrzyknięty *http.Client, http.NewRequestWithContext, zamknięcie body i ograniczony odczyt; endpoint https://openrouter.ai/api/v1/chat/completions, POST, Authorization: Bearer z OPENROUTER_API_KEY. ModelId wymagany i konfigurowalny. Endpoint override wyłącznie według allowlist; lokalny stub jest konfiguracją testową. API key nie jest serializowany w DTO/checkpoint/log.

Pierwsza implementacja: stream=false; worker pokazuje postęp zadań. Request zawiera messages, model, max_tokens oraz response_format=json_schema, strict=true. Provider preferences ustawiają require_parameters=true. Wynik nadal przechodzi lokalny validator. Nieobsługiwany model/endpoint daje błąd capability, bez cichego downgrade albo zmiany modelu. [API OpenRouter](https://openrouter.ai/docs/api_reference/overview), [Structured Outputs](https://openrouter.ai/docs/guides/features/structured-outputs).

Konfiguracja produktu: provider=openrouter, apiKeyEnv=OPENROUTER_API_KEY, timeoutSeconds=60, maxOutputTokens=3000. Model oraz maksymalny koszt analizy ustala konfiguracja. Profil modelu określa contextWindow i schema capabilities. Wartości60s/3000 są decyzją produktu; rzeczywisty koszt i limit okna kwalifikuje T27.

AnalysisResponse normalizuje generationId, requestedModel, actualModel, finishReason, usage i dostępny koszt. Brak kosztu to UNKNOWN, nie zero. Truncation, invalid JSON lub error w body HTTP200 nie jest sukcesem pełnej analizy. Transport nie blokuje event loop TUI; oczekiwanie odbywa się w workerze. Cancel nie gwarantuje zwrotu opłaty za rozpoczęte przetwarzanie; nieznane usage pozostaje nierozliczone.

Retry ma jednego właściciela: T26. 400/401/403 i402 insufficient credits bez retry; 429 oraz transient5xx maksymalnie2 retries, z Retry-After, deadline i budżetem. Szczególny402 in-flight budget jest retryable tylko przy rozpoznanym reason i Retry-After, w tych samych limitach. Raw error metadata jest redagowane. [Error Handling](https://openrouter.ai/docs/api_reference/errors-and-debugging).

Normalna regresja używa lokalnego HTTP stubu. Gate T20 zawiera dodatkowy opt-in smoke test rzeczywistego OpenRouter na syntetycznym fixture z małym jawnym budżetem; nie wymaga kodu prywatnego repo.

## 9. TUI i kontrola współbieżności Go
Bubble Tea v2 używa Init() tea.Cmd, Update(tea.Msg) (tea.Model, tea.Cmd), View() tea.View. Tylko Update zmienia stan; Cmd zwraca Msg z wersją sesji, a stary wynik jest odrzucany. Worker używa ograniczonej puli i context cancel; potwierdza zapis po commit. Shutdown kończy goroutines i zamyka zasoby. Role/provenance nadaje silnik, a nie transport DTO. Patrz GO-DESIGN §2/5.

## 10. Właściciele Go, transport i budżet
[GO-EXECUTION](GO-EXECUTION.md) określa pliki i wcześniejsze karty kontraktów. SessionStore.Commit zapisuje atomowo aggregate + commandId/payload hash + oryginalny result; dedup poprzedza expectedVersion. T65 definiuje lokalny HTTP JSON transport komend/zapytań i role channels. T66/T67 są jedynym właścicielem rezerwacji/rozliczenia budżetu; brak ważnej ceny w hard cap blokuje HTTP. UNKNOWN zachowuje reserved także po restarcie; kolejne próby muszą mieścić się w pozostałym budżecie.

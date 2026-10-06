# Mapa danych między zadaniami

C = publiczny kontrakt/wybrany fixture; E = evidence/manifest gate bez implementacji. Dokładne requiredExports są w contexts/Tnn.json; całość dla loadera w [context-flow.json](context-flow.json). Wszystkie artefakty produktu są planned.

| Zadanie | Wejścia | Co przekazuje następnemu wykonawcy |
|---|---|---|
| [T01](contexts/T01.md) | — | go.mod/go.sum/toolchain, layout i polecenia build/check |
| [T02](contexts/T02.md) | T01 [C] | ADR wersji, platform matrix, parser limitations i licence evidence |
| [T03](contexts/T03.md) | T01 [C] | Manifest/Handoff schema, validation API i permission errors |
| [T04](contexts/T04.md) | T01 [C] | dataset manifest, split/hash i fixture IDs; held-out labels poza promptem implementera |
| [T05](contexts/T05.md) | T01 [C] | ID/SnapshotRef/SourceRef/Provenance/ErrorCode, JSON fields/schema version |
| [T06](contexts/T06.md) | T05 [C] | Graph/Node/Edge/Assessment/Evidence/requirements fields oraz invariant fixtures |
| [T07](contexts/T07.md) | T06 [C], T12 [C], T61 [C], T11 [C] | Validate signature, Diagnostic codes i wrong-ref fixture |
| [T08](contexts/T08.md) | T06 [C] | grammar version, productions i pojedynczy canonical example |
| [T09](contexts/T09.md) | T08 [C], T11 [C] | Document/AST/Parse/Compile signatures, diagnostics i parse fixture |
| [T10](contexts/T10.md) | T09 [C], T06 [C] | Format/import/export version, roundtrip fixture i trust rules |
| [T11](contexts/T11.md) | T06 [C], T08 [C] | ReviewDefinition/ReviewPolicy fields, requirement rules i policy fixture |
| [T12](contexts/T12.md) | T61 [C] | Collect/Reader signatures, RevisionRange/options, immutable snapshot manifest |
| [T13](contexts/T13.md) | T12 [C] | path guard/classification API, symlink/rename fixture i safety evidence |
| [T14](contexts/T14.md) | T12 [C], T13 [C], T02 [E], T61 [C] | Index/Catalog bindings, symbol identity i Java support matrix |
| [T15](contexts/T15.md) | T14 [C], T59 [C] | DetectSpring oraz source.FactBatch schema; transaction/DI fixture |
| [T16](contexts/T16.md) | T14 [C], T59 [C] | DetectContracts i route/event Fact kinds; DTO/event fixture |
| [T17](contexts/T17.md) | T14 [C], T13 [C], T59 [C] | DetectData/MigrationSource i constraint/migration fixture |
| [T18](contexts/T18.md) | T14 [C], T12 [C] | ImportEvidence/ExecutionManifest fields, XML-to-outcome fixture |
| [T19](contexts/T19.md) | T63 [C], T05 [C] | BuildContext/Task/Budget/ContextPackage z deterministic facts i omissions |
| [T20](contexts/T20.md) | T05 [C], T02 [E] | ModelClient/Request/Response/ProviderError, usage semantics i sanitized HTTP fixtures |
| [T21](contexts/T21.md) | T19 [C], T20 [C] | PrepareOutgoing/PrepareOutgoingRequest i OutgoingPolicy, redaction fixture |
| [T22](contexts/T22.md) | T19 [C], T67 [C], T07 [C] | analysis.Service constructor/ExtractFacts, source.FactBatch i deterministic merge fixture |
| [T23](contexts/T23.md) | T22 [C], T11 [C] | Interpret/Fragment/ValidatedFragment i graph semantic fixture |
| [T24](contexts/T24.md) | T23 [C], T68 [C] | Merge i validated fragments; runtime routing/prompt/schema version manifest |
| [T25](contexts/T25.md) | T24 [C], T28 [C], T66 [C], T67 [C] | Scheduler/AnalysisRunner/job commands, job states i checkpoint shape |
| [T26](contexts/T26.md) | T25 [C], T20 [C] | RetryPolicy/execution wrapper, attemptID/repair limits i error classification |
| [T27](contexts/T27.md) | T04 [E], T23 [C], T26 [C] | model/profile/pricing versions, quality/cost metrics i holdout evidence digest |
| [T28](contexts/T28.md) | T62 [C], T02 [E] | sqlite.New/Commit/Load/checkpoints, schema version i atomic dedup tests |
| [T29](contexts/T29.md) | T28 [C], T62 [C], T12 [C] | engine.New/Service lifecycle, Session/CommandResult i command transaction guards |
| [T30](contexts/T30.md) | T29 [C], T11 [C] | CalculateCoverage/GetCoverage, numerator/denominator/waiver fixtures |
| [T31](contexts/T31.md) | T29 [C], T30 [C] | RecordDecision/ProposeDecision, Actor channel guards i decision fixture |
| [T32](contexts/T32.md) | T29 [C], T30 [C] | RecordVisit/depth events i visitedDistinct fixture |
| [T33](contexts/T33.md) | T31 [C], T24 [C], T14 [C], T59 [C] | UpdateSnapshot/invalidation rules i stale dependency fixture |
| [T34](contexts/T34.md) | T25 [C], T28 [C], T29 [C], T64 [C] | Recover/ResumeJob, checkpoint+ledger recovery i kill/restart evidence |
| [T35](contexts/T35.md) | T31 [C], T24 [C] | RecordFeedback, feedback DTO/history i reanalysis fixture |
| [T36](contexts/T36.md) | T30 [C], T31 [C], T32 [C] | presentation.New/GetView/ViewQuery/ReviewView fields i paging fixture |
| [T37](contexts/T37.md) | T36 [C], T10 [C] | RenderReport/options, canonical export fixture/schema/hash |
| [T38](contexts/T38.md) | T65 [C], T37 [C], T35 [C] | CLI command/exit-code contract, client deps i helper launch recipe |
| [T39](contexts/T39.md) | T36 [C], T65 [C], T02 [E] | tui.Model/Update/Cmd/View/client port i focus/state contracts |
| [T40](contexts/T40.md) | T39 [C], T32 [C], T69 [C], T70 [C] | navigation ActionID mapping i focus/history behavior cases |
| [T41](contexts/T41.md) | T39 [C], T69 [C], T70 [C] | EvidenceView renderer/viewport state i source display cases |
| [T42](contexts/T42.md) | T40 [C], T31 [C], T35 [C] | forms/confirm/quit handlers, draft/commandID semantics i conflict fixture |
| [T43](contexts/T43.md) | T39 [C], T40 [C], T41 [C] | terminal capability matrix, fallback behavior i restoration evidence |
| [T44](contexts/T44.md) | T42 [C], T25 [C] | palette/search/filter/job handlers i registry integration cases |
| [T45](contexts/T45.md) | T36 [C], T38 [C], T65 [C] | agent.Service/ToolCall/Result/AgentPrincipal, paging i text capabilities |
| [T46](contexts/T46.md) | T45 [C], T21 [C] | MCP stdio launch/capabilities/schema i agent credential integration |
| [T47](contexts/T47.md) | T24 [C], T07 [C], T45 [C] | VerifyAuthorGraph/import contract i forged provenance fixture |
| [T48](contexts/T48.md) | T46 [C], T47 [C], T68 [C] | host config/skill manifest i real-host capability evidence |
| [T49](contexts/T49.md) | T46 [C], T42 [C], T34 [C], T65 [C] | events envelope/version/resync and subscriber integration cases |
| [T50](contexts/T50.md) | T37 [C], T38 [C], T33 [C] | CI validate artifact/exit-code contract i stale report fixture |
| [T51](contexts/T51.md) | T38 [C], T43 [E], T46 [E], T02 [E] | per-platform binary URIs+SHA256, version/toolchain/SBOM/licences |
| [T52](contexts/T52.md) | T51 [E], T48 [C], T50 [C], T60 [E] | onboarding paths/versions and walkthrough evidence |
| [T53](contexts/T53.md) | T28 [C], T51 [E], T65 [C] | Backup/Restore/Migrate API, DB version transition i rollback evidence |
| [T54](contexts/T54.md) | T34 [C], T51 [E], T21 [C] | doctor/DiagnosticReport/redaction/runbook contract |
| [T55](contexts/T55.md) | T44 [C], T49 [C], T50 [C], T53 [C], T27 [E] | E2E build/fixture hashes, scenario results and failures index |
| [T56](contexts/T56.md) | T54 [C], T55 [E] | security/performance metrics and release-blocking findings |
| [T57](contexts/T57.md) | T55 [E], T27 [E] | usability/quality gate counts and acceptance evidence, no personal data |
| [T58](contexts/T58.md) | T56 [E], T57 [E], T52 [E] | release manifest/signoff/unresolved items and support owner |
| [T59](contexts/T59.md) | T14 [C], T02 [E] | Resolve/DependencyIndex, candidate certainty/unknown i resolution fixture |
| [T60](contexts/T60.md) | T51 [E] | Formula/Scoop/Winget manifest versions/checksums i install evidence |
| [T61](contexts/T61.md) | T05 [C] | source.ChangeSet/Catalog/FactBatch/DependencyIndex fields and Lookup |
| [T62](contexts/T62.md) | T06 [C], T11 [C] | engine.SessionAggregate/Mutation/SessionStore/CheckpointStore + atomic Commit contract |
| [T63](contexts/T63.md) | T13 [C], T15 [C], T16 [C], T17 [C], T18 [C], T59 [C] | pipeline.CollectFacts/Result and detector integration fixture |
| [T64](contexts/T64.md) | T29 [C] | worker.Run/StartOrConnect/Endpoint/Config and discovery/auth files semantics |
| [T65](contexts/T65.md) | T64 [C], T34 [C], T26 [C], T35 [C], T36 [C], T69 [C], T33 [C] | localapi.NewHandler/NewClient/Call, wire DTO/operation enum and app constructors |
| [T66](contexts/T66.md) | T28 [C], T20 [C] | BudgetLedger/Reservation/Settlement/BudgetState, micro-USD and durable schema |
| [T67](contexts/T67.md) | T66 [C], T21 [C] | NewModelGate/PriceSource/PriceQuote and denied/unknown-cost fixture |
| [T68](contexts/T68.md) | T03 [C] | AGENTS/role/skill bundle IDs+versions and host permissions matrix |
| [T69](contexts/T69.md) | T36 [C], T18 [C], T12 [C] | Navigate/NavigationState/SourceReader/GetEvidence/EvidenceView |
| [T70](contexts/T70.md) | T39 [C] | ActionID/InputScope/BindingSpec/ResolveAction/registry/help and input consumption rules |

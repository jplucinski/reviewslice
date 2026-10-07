package review

// RepoID identifies a repository for one review session.
type RepoID string

// SymbolID identifies a source symbol. Empty means the ref names no symbol.
type SymbolID string

// AuthorID identifies the human, agent, or tool that authored a record.
type AuthorID string

// RunID identifies an analysis run. Empty means the field was omitted.
type RunID string

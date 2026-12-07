package syntax

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/zema1/wasitter"
)

// ErrUnknownLanguage is returned when a requested language is not registered.
var ErrUnknownLanguage = errors.New("syntax: unknown language")

// GrammarSpec describes one Tree-sitter WASM grammar module.
type GrammarSpec struct {
	Name       string
	Extensions []string
	WASM       []byte
	ExportName string
}

// Registry maps language names and file extensions to Tree-sitter WASM grammars
// and shares a wazero compilation cache across sessions.
type Registry struct {
	mu      sync.RWMutex
	specs   map[string]GrammarSpec
	extLang map[string]string
	cache   wazero.CompilationCache
}

// NewRegistry constructs an empty grammar registry with a shared wazero compilation cache.
func NewRegistry() *Registry {
	return &Registry{
		specs:   make(map[string]GrammarSpec),
		extLang: make(map[string]string),
		cache:   wazero.NewCompilationCache(),
	}
}

// Close releases the shared wazero compilation cache.
func (r *Registry) Close(ctx context.Context) error {
	r.mu.Lock()
	cache := r.cache
	r.cache = nil
	r.mu.Unlock()
	if cache == nil {
		return nil
	}
	return cache.Close(ctx)
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry
)

// DefaultRegistry returns the process-wide registry preloaded with bundled grammars.
func DefaultRegistry() *Registry {
	defaultOnce.Do(func() {
		defaultReg = NewRegistry()
		registerBuiltins(defaultReg)
	})
	return defaultReg
}

// Register adds or replaces a grammar spec by normalized language name.
func (r *Registry) Register(spec GrammarSpec) error {
	name := strings.ToLower(strings.TrimSpace(spec.Name))
	if name == "" {
		return fmt.Errorf("syntax: grammar name is required")
	}
	if len(spec.WASM) == 0 {
		return fmt.Errorf("syntax: grammar %q has empty WASM bytes", name)
	}
	normalized := GrammarSpec{
		Name:       name,
		WASM:       slices.Clone(spec.WASM),
		ExportName: strings.TrimSpace(spec.ExportName),
	}
	if normalized.ExportName == "" {
		normalized.ExportName = name
	}
	for _, ext := range spec.Extensions {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if !slices.Contains(normalized.Extensions, e) {
			normalized.Extensions = append(normalized.Extensions, e)
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.specs[name] = normalized
	for ext, lang := range r.extLang {
		if lang == name {
			delete(r.extLang, ext)
		}
	}
	for _, ext := range normalized.Extensions {
		r.extLang[ext] = name
	}
	return nil
}

// RegisterFile loads a grammar WASM file from disk and registers it.
func (r *Registry) RegisterFile(name string, extensions []string, exportName string, wasmPath string) error {
	data, err := os.ReadFile(wasmPath)
	if err != nil {
		return fmt.Errorf("syntax: read grammar %q (%s): %w", name, wasmPath, err)
	}
	return r.Register(GrammarSpec{
		Name:       name,
		Extensions: extensions,
		WASM:       data,
		ExportName: exportName,
	})
}

// LanguageForPath resolves a registered language name from a file path extension.
func (r *Registry) LanguageForPath(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	lang, ok := r.extLang[ext]
	return lang, ok
}

// Languages returns all registered language names in sorted order.
func (r *Registry) Languages() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.specs))
	for name := range r.specs {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Session owns one sequential wasitter Runtime, Language, and Parser.
// Reuse a Session across multiple files in the same goroutine; close all Trees
// and Queries before calling Close.
type Session struct {
	rt     *wasitter.Runtime
	lang   *wasitter.Language
	parser *wasitter.Parser
}

// Open instantiates a new parser session for the named language.
func (r *Registry) Open(ctx context.Context, language string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := strings.ToLower(strings.TrimSpace(language))
	r.mu.RLock()
	spec, ok := r.specs[name]
	cache := r.cache
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownLanguage, language)
	}
	if cache == nil {
		return nil, errors.New("syntax: registry is closed")
	}

	opts := wasitter.RuntimeOptions{
		RuntimeConfig: wazero.NewRuntimeConfig().WithCompilationCache(cache),
	}
	rt, err := wasitter.NewRuntimeWithOptions(ctx, spec.WASM, opts)
	if err != nil {
		return nil, fmt.Errorf("syntax: create runtime for %s: %w", name, err)
	}
	lang, err := rt.LoadLanguage(spec.ExportName)
	if err != nil {
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: load language %s: %w", name, err)
	}
	parser, err := wasitter.NewParserWithRuntime(rt)
	if err != nil {
		_ = lang.Close()
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: create parser for %s: %w", name, err)
	}
	if err := parser.SetLanguage(lang); err != nil {
		_ = parser.Close()
		_ = lang.Close()
		_ = rt.Close()
		return nil, fmt.Errorf("syntax: set language %s: %w", name, err)
	}
	return &Session{rt: rt, lang: lang, parser: parser}, nil
}

// Language returns the underlying wasitter Language for query construction.
func (s *Session) Language() *wasitter.Language {
	return s.lang
}

// Parse parses UTF-8 source bytes using the session's language.
func (s *Session) Parse(ctx context.Context, src []byte) (*wasitter.Tree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.parser.ParseContext(ctx, src, nil)
}

// NewQuery compiles a Tree-sitter S-expression query for this session's language.
func (s *Session) NewQuery(pattern string) (*wasitter.Query, error) {
	return wasitter.NewQuery(s.lang, pattern)
}

// Close releases parser, language, and runtime in reverse dependency order.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	var firstErr error
	if s.parser != nil {
		if err := s.parser.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.lang != nil {
		if err := s.lang.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.rt != nil {
		if err := s.rt.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

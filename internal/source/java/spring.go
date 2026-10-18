package java

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// DetectSpring collects Spring-related facts from an indexed Java catalog and
// local dependency resolution. The detector performs no I/O.
func DetectSpring(catalog source.Catalog, dependencies source.DependencyIndex) source.FactBatch {
	jc, _ := catalog.(*Catalog)
	snap := dependencies.Snapshot
	if jc != nil {
		snap = jc.Snapshot
	}
	batch := source.FactBatch{Snapshot: snap}

	if jc == nil {
		return batch
	}

	byID := make(map[review.SymbolID]Symbol, len(jc.symbols))
	typesBySimple := make(map[string][]Symbol)
	for _, s := range jc.Symbols() {
		byID[s.ID] = s
		if s.Kind == SymbolKindType {
			typesBySimple[s.Name] = append(typesBySimple[s.Name], s)
		}
	}
	unresolved := unresolvedNames(dependencies)

	var facts []source.Fact
	for _, file := range jc.Files() {
		if len(file.Bytes) == 0 {
			continue
		}
		for _, sym := range file.Symbols {
			switch sym.Kind {
			case SymbolKindMethod, SymbolKindTest:
				ann := methodAnnotations(file.Bytes, sym.StartLine)
				subject := string(sym.ID)
				ref := symbolRef(jc.Snapshot, file.ContentHash, sym)
				for _, a := range ann {
					kind, text := mapRuntimeAnnotation(a)
					if kind == "" {
						continue
					}
					facts = append(facts, source.Fact{
						Type:       "java.spring",
						Kind:       kind,
						Subject:    subject,
						Value:      source.FactValue{Type: "annotation", Text: text},
						SourceRefs: []review.SourceRef{ref},
						Certainty:  source.CertaintyFact,
					})
				}
			case SymbolKindField:
				if !fieldHasAutowired(file.Bytes, sym.StartLine) {
					continue
				}
				fieldType := fieldTypeName(file.Bytes, sym.StartLine, sym.Name)
				subject := string(sym.ID)
				ref := symbolRef(jc.Snapshot, file.ContentHash, sym)
				certainty := injectionCertainty(fieldType, typesBySimple, unresolved)
				facts = append(facts, source.Fact{
					Type:       "java.spring",
					Kind:       "bean",
					Subject:    subject,
					Value:      source.FactValue{Type: "injection", Text: fieldType},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  certainty,
				})
			}
		}
	}

	transactional := make(map[review.SymbolID]struct{})
	for _, f := range facts {
		if f.Kind == "transaction" && f.Value.Type == "annotation" {
			transactional[review.SymbolID(f.Subject)] = struct{}{}
		}
	}
	for _, edge := range dependencies.Edges {
		if edge.Kind != "call" {
			continue
		}
		if _, ok := transactional[edge.To.SymbolID]; !ok {
			continue
		}
		fromSym, okFrom := byID[edge.From.SymbolID]
		toSym, okTo := byID[edge.To.SymbolID]
		if okFrom && okTo && fromSym.OwnerID != "" && fromSym.OwnerID == toSym.OwnerID {
			continue
		}
		facts = append(facts, source.Fact{
			Type:       "java.spring",
			Kind:       "transaction",
			Subject:    string(edge.To.SymbolID),
			Value:      source.FactValue{Type: "evidence", Text: "proxy_call"},
			SourceRefs: []review.SourceRef{edge.From, edge.To},
			Certainty:  source.CertaintyFact,
		})
	}

	slices.SortFunc(facts, func(a, b source.Fact) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Subject, b.Subject); c != 0 {
			return c
		}
		return strings.Compare(a.Value.Type, b.Value.Type)
	})
	batch.Facts = facts
	return batch
}

var annotationLine = regexp.MustCompile(`@([A-Za-z_][\w]*)`)

func methodAnnotations(body []byte, methodLine int) []string {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return nil
	}
	var out []string
	for i := methodLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		for _, m := range annotationLine.FindAllStringSubmatch(line, -1) {
			if len(m) > 1 {
				out = append(out, m[1])
			}
		}
	}
	return out
}

func mapRuntimeAnnotation(name string) (kind, text string) {
	switch name {
	case "Transactional":
		return "transaction", "@Transactional"
	case "Async":
		return "async", "@Async"
	case "Retryable", "Retry":
		return "retry", "@" + name
	case "TimeLimiter", "Timeout":
		return "timeout", "@" + name
	default:
		return "", ""
	}
}

func fieldHasAutowired(body []byte, fieldLine int) bool {
	lines := strings.Split(string(body), "\n")
	if fieldLine <= 0 || fieldLine > len(lines) {
		return false
	}
	for i := fieldLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@") {
			if strings.Contains(line, "@Autowired") || strings.Contains(line, "@Inject") {
				return true
			}
			continue
		}
		break
	}
	return strings.Contains(lines[fieldLine-1], "@Autowired")
}

var fieldDecl = regexp.MustCompile(`\b([A-Za-z_][\w.<>,\s]*?)\s+([A-Za-z_]\w*)\s*;`)

func fieldTypeName(body []byte, fieldLine int, fieldName string) string {
	lines := strings.Split(string(body), "\n")
	if fieldLine <= 0 || fieldLine > len(lines) {
		return ""
	}
	line := lines[fieldLine-1]
	if m := fieldDecl.FindStringSubmatch(line); len(m) >= 3 && m[2] == fieldName {
		return strings.TrimSpace(strings.Fields(strings.TrimSpace(m[1]))[len(strings.Fields(strings.TrimSpace(m[1])))-1])
	}
	return fieldName
}

func injectionCertainty(typeName string, types map[string][]Symbol, unresolved map[string]struct{}) source.Certainty {
	simple := typeName
	if idx := strings.LastIndex(typeName, "."); idx >= 0 {
		simple = typeName[idx+1:]
	}
	if _, ok := unresolved[simple]; ok {
		return source.CertaintyUnknown
	}
	if _, ok := unresolved[typeName]; ok {
		return source.CertaintyUnknown
	}
	if len(types[simple]) > 0 {
		return source.CertaintyFact
	}
	return source.CertaintyUnknown
}

func unresolvedNames(idx source.DependencyIndex) map[string]struct{} {
	out := make(map[string]struct{}, len(idx.Unresolved))
	for _, c := range idx.Unresolved {
		if c.Certainty != source.CertaintyUnknown {
			continue
		}
		out[c.Name] = struct{}{}
	}
	return out
}

func symbolRef(snap review.SnapshotRef, contentHash string, sym Symbol) review.SourceRef {
	return review.SourceRef{
		Snapshot:    snap,
		Side:        sym.Side,
		Path:        sym.Path,
		ContentHash: contentHash,
		SymbolID:    sym.ID,
		StartLine:   sym.StartLine,
		EndLine:     sym.EndLine,
	}
}

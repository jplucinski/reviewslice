package java

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// DetectData collects JPA entity/index/constraint facts and migration signals.
// The detector performs no I/O.
func DetectData(catalog source.Catalog, dependencies source.DependencyIndex, migrations []source.MigrationSource) source.FactBatch {
	jc, _ := catalog.(*Catalog)
	snap := dependencies.Snapshot
	if jc != nil {
		snap = jc.Snapshot
	}
	batch := source.FactBatch{Snapshot: snap}
	if jc == nil {
		batch.Diagnostics = migrationDiagnostics(snap, migrations)
		return batch
	}

	var facts []source.Fact
	for _, file := range jc.Files() {
		if len(file.Bytes) == 0 {
			continue
		}
		for _, sym := range file.Symbols {
			ref := symbolRef(jc.Snapshot, file.ContentHash, sym)
			switch sym.Kind {
			case SymbolKindType:
				ann := declarationAnnotations(file.Bytes, sym.StartLine)
				if !hasAnnotation(ann, "Entity") {
					continue
				}
				subject := string(sym.ID)
				facts = append(facts, source.Fact{
					Type:       "java.data",
					Kind:       "entity",
					Subject:    subject,
					Value:      source.FactValue{Type: "jpa", Text: sym.Name},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  source.CertaintyFact,
				})
				tableAnn := joinAnnotationText(file.Bytes, sym.StartLine, "Table")
				for _, cols := range uniqueConstraintsFromTable(tableAnn) {
					facts = append(facts, source.Fact{
						Type:       "java.data",
						Kind:       "constraint",
						Subject:    subject,
						Value:      source.FactValue{Type: "unique", Text: cols},
						SourceRefs: []review.SourceRef{ref},
						Certainty:  source.CertaintyFact,
					})
				}
			case SymbolKindField:
				if cols, ok := fieldUniqueConstraint(file.Bytes, sym.StartLine, sym.Name); ok {
					owner := string(sym.OwnerID)
					if owner == "" {
						owner = string(sym.ID)
					}
					facts = append(facts, source.Fact{
						Type:       "java.data",
						Kind:       "constraint",
						Subject:    owner,
						Value:      source.FactValue{Type: "unique", Text: cols},
						SourceRefs: []review.SourceRef{ref},
						Certainty:  source.CertaintyFact,
					})
				}
			}
		}
	}

	facts = append(facts, migrationFacts(snap, migrations)...)
	slices.SortFunc(facts, func(a, b source.Fact) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Subject, b.Subject); c != 0 {
			return c
		}
		return strings.Compare(a.Value.Text, b.Value.Text)
	})
	batch.Facts = facts
	batch.Diagnostics = migrationDiagnostics(snap, migrations)
	return batch
}

var (
	uniqueColumnRe     = regexp.MustCompile(`(?i)unique\s*=\s*true`)
	uniqueColumnsRe    = regexp.MustCompile(`(?i)columnNames\s*=\s*\{([^}]+)\}`)
	dropTableRe        = regexp.MustCompile(`(?i)\bDROP\s+TABLE\s+([` + "`" + `"\w]+)`)
	dropColumnRe       = regexp.MustCompile(`(?i)\bALTER\s+TABLE\s+([` + "`" + `"\w]+).*?\bDROP\s+COLUMN\b`)
	truncateRe         = regexp.MustCompile(`(?i)\bTRUNCATE\s+TABLE\s+([` + "`" + `"\w]+)`)
	rollbackLineRe     = regexp.MustCompile(`(?i)\bROLLBACK\b`)
	unsupportedDialect = []struct {
		re   *regexp.Regexp
		code string
	}{
		{regexp.MustCompile(`(?i)\bEXEC\s+sp_`), "sql.dialect.unsupported"},
		{regexp.MustCompile(`(?i)\bEXECUTE\s+IMMEDIATE\b`), "sql.dialect.unsupported"},
		{regexp.MustCompile(`(?i)\bTOP\s+\d+\b`), "sql.dialect.unsupported"},
	}
)

func declarationAnnotations(body []byte, declLine int) []string {
	return annotationsAbove(body, declLine)
}

func annotationsAbove(body []byte, declLine int) []string {
	lines := strings.Split(string(body), "\n")
	if declLine <= 0 || declLine > len(lines) {
		return nil
	}
	var out []string
	for i := declLine - 2; i >= 0; i-- {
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

func hasAnnotation(ann []string, name string) bool {
	return slices.Contains(ann, name)
}

func joinAnnotationText(body []byte, declLine int, name string) string {
	lines := strings.Split(string(body), "\n")
	if declLine <= 0 || declLine > len(lines) {
		return ""
	}
	var parts []string
	for i := declLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		if strings.Contains(line, "@"+name) || strings.Contains(line, name) {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, " ")
}

func uniqueConstraintsFromTable(tableText string) []string {
	if tableText == "" {
		return nil
	}
	var out []string
	for _, m := range uniqueColumnsRe.FindAllStringSubmatch(tableText, -1) {
		if len(m) < 2 {
			continue
		}
		cols := normalizeColumnList(m[1])
		if cols != "" {
			out = append(out, cols)
		}
	}
	return out
}

func normalizeColumnList(raw string) string {
	raw = strings.ReplaceAll(raw, "\"", "")
	raw = strings.ReplaceAll(raw, "'", "")
	parts := strings.Split(raw, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, ",")
}

func fieldUniqueConstraint(body []byte, fieldLine int, fieldName string) (string, bool) {
	lines := strings.Split(string(body), "\n")
	if fieldLine <= 0 || fieldLine > len(lines) {
		return "", false
	}
	var block []string
	for i := fieldLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@") {
			block = append(block, line)
			continue
		}
		break
	}
	block = append(block, strings.TrimSpace(lines[fieldLine-1]))
	joined := strings.Join(block, " ")
	if !strings.Contains(joined, "@Column") {
		return "", false
	}
	if uniqueColumnRe.MatchString(joined) {
		return fieldName, true
	}
	for _, m := range uniqueColumnsRe.FindAllStringSubmatch(joined, -1) {
		if len(m) >= 2 {
			return normalizeColumnList(m[1]), true
		}
	}
	return "", false
}

func migrationFacts(snap review.SnapshotRef, migrations []source.MigrationSource) []source.Fact {
	var facts []source.Fact
	for _, m := range migrations {
		if len(m.Bytes) == 0 {
			continue
		}
		text := string(m.Bytes)
		ref := migrationRef(snap, m)
		upper := strings.ToUpper(text)
		if rollbackLineRe.MatchString(upper) {
			facts = append(facts, source.Fact{
				Type:       "java.data",
				Kind:       "migration",
				Subject:    m.Path,
				Value:      source.FactValue{Type: "rollback", Text: "unknown"},
				SourceRefs: []review.SourceRef{ref},
				Certainty:  source.CertaintyUnknown,
			})
		}
		table := destructiveTableName(text)
		if table != "" {
			facts = append(facts, source.Fact{
				Type:       "java.data",
				Kind:       "migration",
				Subject:    m.Path,
				Value:      source.FactValue{Type: "compatibility", Text: "topic=schema." + table + ".compatibility"},
				SourceRefs: []review.SourceRef{ref},
				Certainty:  source.CertaintyFact,
			})
		}
	}
	return facts
}

func migrationDiagnostics(snap review.SnapshotRef, migrations []source.MigrationSource) []source.Diagnostic {
	var out []source.Diagnostic
	for _, m := range migrations {
		text := string(m.Bytes)
		for _, rule := range unsupportedDialect {
			if rule.re.MatchString(text) {
				out = append(out, source.Diagnostic{
					Code:    rule.code,
					Path:    m.Path,
					Message: "unsupported SQL dialect in migration",
				})
				break
			}
		}
	}
	return out
}

func destructiveTableName(sql string) string {
	if m := dropColumnRe.FindStringSubmatch(sql); len(m) >= 2 {
		return trimSQLIdent(m[1])
	}
	if m := dropTableRe.FindStringSubmatch(sql); len(m) >= 2 {
		return trimSQLIdent(m[1])
	}
	if m := truncateRe.FindStringSubmatch(sql); len(m) >= 2 {
		return trimSQLIdent(m[1])
	}
	return ""
}

func trimSQLIdent(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "`\"")
	if idx := strings.LastIndex(s, "."); idx >= 0 {
		s = s[idx+1:]
	}
	return s
}

func migrationRef(snap review.SnapshotRef, m source.MigrationSource) review.SourceRef {
	return review.SourceRef{
		Snapshot:    snap,
		Side:        m.Side,
		Path:        m.Path,
		ContentHash: m.ContentHash,
	}
}

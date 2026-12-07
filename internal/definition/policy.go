package definition

import (
	"strings"
	"unicode/utf8"
)

// Policy error codes. Callers match them with errors.Is.
var (
	ErrInvalidPolicy          = &PolicyError{Code: "invalid_policy"}
	ErrNAReasonRequired       = &PolicyError{Code: "not_applicable_requires_reason"}
	ErrNAAuthorRequired       = &PolicyError{Code: "not_applicable_requires_author"}
	ErrConcurrencyObligations = &PolicyError{Code: "concurrency_obligations"}
	ErrCompatibilityRequired  = &PolicyError{Code: "compatibility_required"}
)

// PolicyError is a stable policy compilation failure.
type PolicyError struct {
	Code string
}

func (e *PolicyError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code
}

func (e *PolicyError) Is(target error) bool {
	other, ok := target.(*PolicyError)
	return ok && other != nil && e != nil && e.Code == other.Code
}

// CompilePolicy parses a CGL review block into typed obligations.
// An invalid document returns an error and a zero policy.
func CompilePolicy(text string) (ReviewPolicy, error) {
	def, err := parsePolicy(text)
	if err != nil {
		return ReviewPolicy{}, err
	}
	return compileDefinition(def)
}

// Activate returns text compiled as the next policy.
// When compilation fails, current is returned unchanged.
func Activate(current ReviewPolicy, text string) (ReviewPolicy, error) {
	next, err := CompilePolicy(text)
	if err != nil {
		return current, err
	}
	return next, nil
}

func compileDefinition(def ReviewDefinition) (ReviewPolicy, error) {
	var obligations []Obligation
	for _, rule := range def.Rules {
		if rule.Dimension == "runtime" && rule.Subtype == "concurrency" {
			if !hasChecks(rule.Checks, CheckSemanticAnalysis, CheckHumanReview, CheckTestRun) {
				return ReviewPolicy{}, ErrConcurrencyObligations
			}
		}
		if rule.Dimension == "contract" && rule.Subtype == "public_api" {
			if !hasChecks(rule.Checks, CheckCompatibility) {
				return ReviewPolicy{}, ErrCompatibilityRequired
			}
		}
		for _, check := range rule.Checks {
			obligations = append(obligations, Obligation{
				Dimension:     rule.Dimension,
				Subtype:       rule.Subtype,
				CheckType:     check,
				Applicability: ApplicabilityApplicable,
			})
		}
	}
	for _, clause := range def.Dimensions {
		switch clause.Applicability {
		case ApplicabilityNotApplicable:
			if strings.TrimSpace(clause.Reason) == "" {
				return ReviewPolicy{}, ErrNAReasonRequired
			}
			if clause.AuthorKind == "" || strings.TrimSpace(clause.AuthorID) == "" {
				return ReviewPolicy{}, ErrNAAuthorRequired
			}
			obligations = append(obligations, Obligation{
				Dimension:     clause.Dimension,
				Applicability: ApplicabilityNotApplicable,
				Reason:        clause.Reason,
				AuthorKind:    clause.AuthorKind,
				AuthorID:      clause.AuthorID,
			})
		case ApplicabilityUnknown:
			obligations = append(obligations, Obligation{
				Dimension:     clause.Dimension,
				Applicability: ApplicabilityUnknown,
				Gap:           true,
			})
		default:
			return ReviewPolicy{}, ErrInvalidPolicy
		}
	}
	if err := validateClasses(def.Classes); err != nil {
		return ReviewPolicy{}, err
	}
	return ReviewPolicy{
		PolicyVersion: def.ID,
		RequiredDepth: def.Depth,
		Obligations:   obligations,
		Actuals:       def.Actuals,
		Protected:     append([]ProtectedArtifactRule(nil), def.Protected...),
		Classes:       append([]AuthorizedClass(nil), def.Classes...),
	}, nil
}

func hasChecks(got []CheckType, want ...CheckType) bool {
	have := map[CheckType]bool{}
	for _, c := range got {
		have[c] = true
	}
	for _, c := range want {
		if !have[c] {
			return false
		}
	}
	return true
}

func parsePolicy(text string) (ReviewDefinition, error) {
	lx := newPolicyLexer(text)
	if lx.peek() != "review" {
		return ReviewDefinition{}, ErrInvalidPolicy
	}
	lx.next()
	id := lx.next()
	if !validPolicyIdent(id) || lx.kind() != pkLBrace {
		return ReviewDefinition{}, ErrInvalidPolicy
	}
	lx.next()
	var def ReviewDefinition
	def.ID = id
	for {
		if lx.kind() == pkRBrace {
			lx.next()
			break
		}
		if lx.kind() == pkEOF {
			return ReviewDefinition{}, ErrInvalidPolicy
		}
		switch lx.peek() {
		case "require":
			check, err := parseRequire(lx)
			if err != nil {
				return ReviewDefinition{}, err
			}
			def.Rules = append(def.Rules, Rule{Checks: []CheckType{check}})
		case "depth":
			depth, err := parseDepth(lx, def.Depth)
			if err != nil {
				return ReviewDefinition{}, err
			}
			def.Depth = depth
		case "actual":
			actual, err := parseActual(lx)
			if err != nil {
				return ReviewDefinition{}, err
			}
			def.Actuals = append(def.Actuals, actual)
		case "protected":
			rule, err := parseProtected(lx)
			if err != nil {
				return ReviewDefinition{}, err
			}
			def.Protected = append(def.Protected, rule)
		case "class":
			cls, err := parseClass(lx)
			if err != nil {
				return ReviewDefinition{}, err
			}
			def.Classes = append(def.Classes, cls)
		default:
			name := lx.next()
			if !validPolicyIdent(name) {
				return ReviewDefinition{}, ErrInvalidPolicy
			}
			switch lx.peek() {
			case ":":
				rule, err := parseScopedRule(lx, name)
				if err != nil {
					return ReviewDefinition{}, err
				}
				def.Rules = append(def.Rules, rule)
			case "unknown":
				lx.next()
				def.Dimensions = append(def.Dimensions, DimensionClause{
					Dimension:     name,
					Applicability: ApplicabilityUnknown,
				})
			case "not_applicable":
				clause, err := parseNotApplicable(lx, name)
				if err != nil {
					return ReviewDefinition{}, err
				}
				def.Dimensions = append(def.Dimensions, clause)
			default:
				return ReviewDefinition{}, ErrInvalidPolicy
			}
		}
	}
	if lx.kind() != pkEOF {
		return ReviewDefinition{}, ErrInvalidPolicy
	}
	return def, nil
}

func parseRequire(lx *policyLexer) (CheckType, error) {
	if lx.next() != "require" {
		return "", ErrInvalidPolicy
	}
	name := lx.next()
	check, ok := parseCheck(name)
	if !ok {
		return "", ErrInvalidPolicy
	}
	return check, nil
}

func parseDepth(lx *policyLexer, already string) (string, error) {
	if already != "" || lx.next() != "depth" {
		return "", ErrInvalidPolicy
	}
	depth := lx.next()
	switch depth {
	case "shallow", "standard", "deep":
		return depth, nil
	default:
		return "", ErrInvalidPolicy
	}
}

func parseActual(lx *policyLexer) (Actual, error) {
	if lx.next() != "actual" {
		return Actual{}, ErrInvalidPolicy
	}
	check, ok := parseCheck(lx.next())
	if !ok || !validReviewStatus(lx.peek()) {
		return Actual{}, ErrInvalidPolicy
	}
	return Actual{CheckType: check, Status: lx.next()}, nil
}

func parseScopedRule(lx *policyLexer, dimension string) (Rule, error) {
	if lx.next() != ":" {
		return Rule{}, ErrInvalidPolicy
	}
	subtype := lx.next()
	if !validPolicyIdent(subtype) || lx.kind() != pkLBrace {
		return Rule{}, ErrInvalidPolicy
	}
	lx.next()
	var checks []CheckType
	for lx.kind() != pkRBrace {
		if lx.kind() == pkEOF || lx.peek() != "require" {
			return Rule{}, ErrInvalidPolicy
		}
		check, err := parseRequire(lx)
		if err != nil {
			return Rule{}, err
		}
		checks = append(checks, check)
	}
	lx.next()
	return Rule{Dimension: dimension, Subtype: subtype, Checks: checks}, nil
}

func parseNotApplicable(lx *policyLexer, dimension string) (DimensionClause, error) {
	if lx.next() != "not_applicable" {
		return DimensionClause{}, ErrInvalidPolicy
	}
	reason := ""
	if lx.kind() == pkString {
		reason = lx.next()
	}
	if strings.TrimSpace(reason) == "" {
		return DimensionClause{}, ErrNAReasonRequired
	}
	if lx.peek() != "authorKind" {
		return DimensionClause{}, ErrNAAuthorRequired
	}
	lx.next()
	kind := lx.next()
	if !validAuthorKind(kind) || lx.peek() != "authorId" {
		return DimensionClause{}, ErrNAAuthorRequired
	}
	lx.next()
	if lx.kind() != pkString {
		return DimensionClause{}, ErrNAAuthorRequired
	}
	authorID := lx.next()
	if strings.TrimSpace(authorID) == "" {
		return DimensionClause{}, ErrNAAuthorRequired
	}
	return DimensionClause{
		Dimension:     dimension,
		Applicability: ApplicabilityNotApplicable,
		Reason:        reason,
		AuthorKind:    kind,
		AuthorID:      authorID,
	}, nil
}

func parseCheck(name string) (CheckType, bool) {
	switch CheckType(name) {
	case CheckSemanticAnalysis, CheckHumanReview, CheckTestRun, CheckStaticAnalysis, CheckCompatibility,
		CheckPropertyCheck, CheckFormalProof, CheckMutationCheck, CheckStagedRollout:
		return CheckType(name), true
	default:
		return "", false
	}
}

func validReviewStatus(s string) bool {
	switch s {
	case "missing", "partial", "satisfied", "stale", "waived":
		return true
	default:
		return false
	}
}

func validAuthorKind(s string) bool {
	switch s {
	case "HUMAN", "AGENT", "TOOL":
		return true
	default:
		return false
	}
}

func validPolicyIdent(s string) bool {
	if s == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 1 {
		return false
	}
	if !isPolicyStart(r) {
		return false
	}
	for _, r := range s {
		if !isPolicyPart(r) {
			return false
		}
	}
	return true
}

func isPolicyStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isPolicyPart(r rune) bool {
	return isPolicyStart(r) || (r >= '0' && r <= '9') || r == '-' || r == '_'
}

const (
	pkEOF = iota
	pkIdent
	pkString
	pkLBrace
	pkRBrace
	pkColon
)

type policyLexer struct {
	src string
	pos int
	cur string
	k   int
}

func newPolicyLexer(src string) *policyLexer {
	lx := &policyLexer{src: src}
	lx.advance()
	return lx
}

func (lx *policyLexer) peek() string {
	if lx.k == pkEOF {
		return ""
	}
	return lx.cur
}

func (lx *policyLexer) kind() int {
	return lx.k
}

func (lx *policyLexer) next() string {
	tok := lx.peek()
	lx.advance()
	return tok
}

func (lx *policyLexer) advance() {
	lx.skip()
	if lx.pos >= len(lx.src) {
		lx.k = pkEOF
		lx.cur = ""
		return
	}
	switch lx.src[lx.pos] {
	case '{':
		lx.pos++
		lx.k = pkLBrace
		lx.cur = "{"
	case '}':
		lx.pos++
		lx.k = pkRBrace
		lx.cur = "}"
	case ':':
		lx.pos++
		lx.k = pkColon
		lx.cur = ":"
	case '"':
		lx.readString()
	default:
		start := lx.pos
		for lx.pos < len(lx.src) && !isPolicySpace(lx.src[lx.pos]) && !isPolicyDelim(lx.src[lx.pos]) {
			lx.pos++
		}
		lx.cur = lx.src[start:lx.pos]
		if lx.cur == "" {
			lx.k = pkEOF
			return
		}
		lx.k = pkIdent
	}
}

func (lx *policyLexer) readString() {
	lx.pos++
	var b strings.Builder
	for lx.pos < len(lx.src) {
		ch := lx.src[lx.pos]
		if ch == '"' {
			lx.pos++
			lx.k = pkString
			lx.cur = b.String()
			return
		}
		if ch == '\\' && lx.pos+1 < len(lx.src) {
			lx.pos++
			b.WriteByte(lx.src[lx.pos])
			lx.pos++
			continue
		}
		if ch == '\n' {
			break
		}
		b.WriteByte(ch)
		lx.pos++
	}
	lx.k = pkEOF
	lx.cur = ""
}

func (lx *policyLexer) skip() {
	for lx.pos < len(lx.src) {
		if isPolicySpace(lx.src[lx.pos]) {
			lx.pos++
			continue
		}
		if strings.HasPrefix(lx.src[lx.pos:], "//") {
			for lx.pos < len(lx.src) && lx.src[lx.pos] != '\n' {
				lx.pos++
			}
			continue
		}
		return
	}
}

func isPolicyDelim(b byte) bool {
	return b == '{' || b == '}' || b == ':' || b == '"'
}

func isPolicySpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

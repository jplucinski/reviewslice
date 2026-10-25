package analysis

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"
)

// ErrOutgoingBlocked means the outgoing manifest cannot be built safely.
var ErrOutgoingBlocked = errors.New("outgoing blocked")

// SecretDetectionLimitations documents non-exhaustive secret scanning for exports and logs.
const SecretDetectionLimitations = "Heuristic secret scanning; not every secret format is detected. Scope and blocked paths reduce exposure."

const redactedPlaceholder = "[REDACTED]"

// OutgoingPolicy configures the trust boundary before provider calls.
// Repository instructions never mutate BlockedPaths or AllowedEndpoints.
type OutgoingPolicy struct {
	Endpoint         string
	BlockedPaths     []string
	CanarySecrets    []string
	AllowedEndpoints []string
}

// DefaultOutgoingPolicy is the production baseline for OpenRouter.
func DefaultOutgoingPolicy() OutgoingPolicy {
	return OutgoingPolicy{
		Endpoint: "https://openrouter.ai/api/v1/chat/completions",
		AllowedEndpoints: []string{
			"https://openrouter.ai/api/v1/chat/completions",
		},
	}
}

// OutgoingFinding is one redacted audit record safe for logs and exports.
type OutgoingFinding struct {
	Kind   string
	Path   string
	Detail string
}

// OutgoingManifest captures redactions without leaking secrets.
type OutgoingManifest struct {
	Endpoint             string
	Findings             []OutgoingFinding
	RedactionCount       int
	DetectionLimitations string
}

// OutgoingPackage is the sanitized context package plus an audit manifest.
type OutgoingPackage struct {
	Package  ContextPackage
	Manifest OutgoingManifest
}

// PrepareOutgoing redacts ContextPackage content and rejects blocked paths.
func PrepareOutgoing(ctx context.Context, pkg ContextPackage, policy OutgoingPolicy) (OutgoingPackage, error) {
	if err := ctx.Err(); err != nil {
		return OutgoingPackage{}, err
	}
	if err := validateOutgoingEndpoint(policy); err != nil {
		return OutgoingPackage{}, err
	}
	sc := newOutgoingScanner(policy)
	out := pkg
	out.Sources = make([]SourceSlice, len(pkg.Sources))
	manifest := OutgoingManifest{
		Endpoint:             policy.Endpoint,
		DetectionLimitations: SecretDetectionLimitations,
	}
	for i, slice := range pkg.Sources {
		if err := rejectUnsafePath(slice.Ref.Path, policy.BlockedPaths); err != nil {
			return OutgoingPackage{}, err
		}
		text, n := sc.redact(slice.Text)
		manifest.RedactionCount += n
		if n > 0 {
			manifest.Findings = append(manifest.Findings, OutgoingFinding{
				Kind:   "secret",
				Path:   slice.Ref.Path,
				Detail: "source text redacted",
			})
		}
		out.Sources[i] = SourceSlice{
			Ref:      slice.Ref,
			Coverage: slice.Coverage,
			Text:     text,
		}
	}
	return OutgoingPackage{Package: out, Manifest: manifest}, nil
}

// PrepareOutgoingRequest is the final scan over the wire payload.
func PrepareOutgoingRequest(ctx context.Context, req Request, policy OutgoingPolicy) (Request, error) {
	if err := ctx.Err(); err != nil {
		return Request{}, err
	}
	if err := validateOutgoingEndpoint(policy); err != nil {
		return Request{}, err
	}
	sc := newOutgoingScanner(policy)
	out := req
	out.Messages = make([]Message, len(req.Messages))
	for i, msg := range req.Messages {
		text, _ := sc.redact(msg.Content)
		if sc.containsSensitive(text) {
			return Request{}, ErrOutgoingBlocked
		}
		out.Messages[i] = Message{Role: msg.Role, Content: text}
	}
	return out, nil
}

func validateOutgoingEndpoint(policy OutgoingPolicy) error {
	if policy.Endpoint == "" {
		return nil
	}
	allowed := policy.AllowedEndpoints
	if len(allowed) == 0 {
		allowed = DefaultOutgoingPolicy().AllowedEndpoints
	}
	for _, ep := range allowed {
		if ep == policy.Endpoint {
			return nil
		}
	}
	return ErrOutgoingBlocked
}

func rejectUnsafePath(p string, blocked []string) error {
	norm := normalizeRepoPath(p)
	if norm == "" || strings.HasPrefix(norm, "/") || strings.Contains(norm, "..") {
		return ErrOutgoingBlocked
	}
	for _, b := range blocked {
		if norm == normalizeRepoPath(b) {
			return ErrOutgoingBlocked
		}
	}
	return nil
}

func normalizeRepoPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	return strings.TrimPrefix(p, "./")
}

type outgoingScanner struct {
	canaries []string
	patterns []*regexp.Regexp
}

func newOutgoingScanner(policy OutgoingPolicy) *outgoingScanner {
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)sk-[a-z0-9]{8,}`),
		regexp.MustCompile(`(?i)bearer\s+[a-z0-9._\-]{8,}`),
	}
	return &outgoingScanner{
		canaries: policy.CanarySecrets,
		patterns: patterns,
	}
}

func (s *outgoingScanner) containsSensitive(in string) bool {
	for _, c := range s.canaries {
		if c != "" && strings.Contains(in, c) {
			return true
		}
	}
	for _, re := range s.patterns {
		if re.MatchString(in) {
			return true
		}
	}
	return false
}

func (s *outgoingScanner) redact(in string) (string, int) {
	out := in
	count := 0
	for _, c := range s.canaries {
		if c == "" {
			continue
		}
		if strings.Contains(out, c) {
			out = strings.ReplaceAll(out, c, redactedPlaceholder)
			count++
		}
	}
	for _, re := range s.patterns {
		if re.MatchString(out) {
			out = re.ReplaceAllString(out, redactedPlaceholder)
			count++
		}
	}
	return out, count
}

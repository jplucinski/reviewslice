package definition

import (
	"path"
	"strings"
)

var (
	ErrClassAuthorizerRequired  = &PolicyError{Code: "class_authorizer_required"}
	ErrIrreversibleRolloutCheck = &PolicyError{Code: "irreversible_cannot_rely_on_rollout"}
)

func parseClass(lx *policyLexer) (AuthorizedClass, error) {
	if lx.next() != "class" {
		return AuthorizedClass{}, ErrInvalidPolicy
	}
	name := lx.next()
	if !validPolicyIdent(name) || lx.kind() != pkLBrace {
		return AuthorizedClass{}, ErrInvalidPolicy
	}
	lx.next()

	cls := AuthorizedClass{Name: name, Reversibility: Reversible}
	for lx.kind() != pkRBrace {
		if lx.kind() == pkEOF {
			return AuthorizedClass{}, ErrInvalidPolicy
		}
		switch lx.peek() {
		case "allow":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			pat := strings.TrimSpace(lx.next())
			if pat == "" {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AllowedPaths = append(cls.AllowedPaths, path.Clean(pat))
		case "forbid":
			lx.next()
			dim := lx.next()
			if !validPolicyIdent(dim) {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.ForbiddenDimensions = append(cls.ForbiddenDimensions, dim)
		case "reversibility":
			lx.next()
			rev := Reversibility(lx.next())
			if rev != Reversible && rev != Irreversible {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.Reversibility = rev
		case "require":
			chk, err := parseRequire(lx)
			if err != nil {
				return AuthorizedClass{}, err
			}
			cls.RequiredChecks = append(cls.RequiredChecks, chk)
		case "authorizedBy":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AuthorizedBy = strings.TrimSpace(lx.next())
		case "authorizedAt":
			lx.next()
			if lx.kind() != pkString {
				return AuthorizedClass{}, ErrInvalidPolicy
			}
			cls.AuthorizedAt = strings.TrimSpace(lx.next())
		default:
			return AuthorizedClass{}, ErrInvalidPolicy
		}
	}
	lx.next()
	return cls, nil
}

func validateClasses(classes []AuthorizedClass) error {
	for _, cls := range classes {
		if len(cls.AllowedPaths) == 0 || len(cls.RequiredChecks) == 0 {
			return ErrInvalidPolicy
		}
		if strings.TrimSpace(cls.AuthorizedBy) == "" {
			return ErrClassAuthorizerRequired
		}
		if cls.Reversibility == Irreversible {
			hasPreMerge := false
			for _, chk := range cls.RequiredChecks {
				if chk != CheckStagedRollout {
					hasPreMerge = true
					break
				}
			}
			if !hasPreMerge {
				return ErrIrreversibleRolloutCheck
			}
		}
	}
	return nil
}

// MatchesPaths returns true only when every changed path matches at least one AllowedPaths pattern.
func (c AuthorizedClass) MatchesPaths(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(p, "\\", "/")), "./")
		matched := false
		for _, pat := range c.AllowedPaths {
			if matchGlob(pat, clean) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

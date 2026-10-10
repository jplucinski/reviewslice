package definition_test

import (
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
)

func TestPolicy(t *testing.T) {
	t.Run("concurrency", func(t *testing.T) {
		p, err := definition.CompilePolicy(`review repo-v1{
  runtime : concurrency {
    require semantic_analysis
    require human_review
    require test_run
  }
  depth standard
  actual human_review missing
}`)
		if err != nil {
			t.Fatal(err)
		}
		if p.PolicyVersion != "repo-v1" {
			t.Fatalf("version = %q", p.PolicyVersion)
		}
		if p.RequiredDepth != "standard" {
			t.Fatalf("depth = %q", p.RequiredDepth)
		}
		if len(p.Actuals) != 1 || p.Actuals[0].CheckType != definition.CheckHumanReview || p.Actuals[0].Status != "missing" {
			t.Fatalf("actuals = %+v", p.Actuals)
		}
		got := checksFor(p, "runtime", "concurrency")
		for _, want := range []definition.CheckType{
			definition.CheckSemanticAnalysis,
			definition.CheckHumanReview,
			definition.CheckTestRun,
		} {
			if !got[want] {
				t.Fatalf("missing %s in %v", want, got)
			}
		}
		_, err = definition.CompilePolicy(`review repo-v1 {
  runtime : concurrency {
    require evidence
  }
}`)
		if !errors.Is(err, definition.ErrInvalidPolicy) {
			t.Fatalf("evidence check error = %v", err)
		}
	})

	t.Run("public_api", func(t *testing.T) {
		p, err := definition.CompilePolicy(`review repo-v1 {
  contract : public_api {
    require compatibility_check
  }
}`)
		if err != nil {
			t.Fatal(err)
		}
		got := checksFor(p, "contract", "public_api")
		if !got[definition.CheckCompatibility] {
			t.Fatalf("checks = %v", got)
		}
	})

	t.Run("unknown_gap", func(t *testing.T) {
		p, err := definition.CompilePolicy(`review repo-v1 {
  security unknown
}`)
		if err != nil {
			t.Fatal(err)
		}
		ob, ok := findDimension(p, "security")
		if !ok || ob.Applicability != definition.ApplicabilityUnknown || !ob.Gap {
			t.Fatalf("obligation = %+v ok=%v", ob, ok)
		}
	})

	t.Run("na_requires_reason", func(t *testing.T) {
		_, err := definition.CompilePolicy(`review repo-v1 {
  data not_applicable
}`)
		if !errors.Is(err, definition.ErrNAReasonRequired) {
			t.Fatalf("error = %v", err)
		}
		_, err = definition.CompilePolicy(`review repo-v1 {
  data not_applicable "generated fixtures only"
}`)
		if !errors.Is(err, definition.ErrNAAuthorRequired) {
			t.Fatalf("author error = %v", err)
		}
		p, err := definition.CompilePolicy(`review repo-v1 {
  data not_applicable "generated fixtures only" authorKind HUMAN authorId "alice"
}`)
		if err != nil {
			t.Fatal(err)
		}
		ob, ok := findDimension(p, "data")
		if !ok || ob.Applicability != definition.ApplicabilityNotApplicable || ob.Reason == "" || ob.AuthorKind != "HUMAN" || ob.AuthorID != "alice" {
			t.Fatalf("obligation = %+v ok=%v", ob, ok)
		}
	})

	t.Run("invalid_keeps_previous", func(t *testing.T) {
		prev, err := definition.CompilePolicy(`review repo-v1 {
  runtime : concurrency {
    require semantic_analysis
    require human_review
    require test_run
  }
}`)
		if err != nil {
			t.Fatal(err)
		}
		next, err := definition.Activate(prev, "this is not a policy")
		if err == nil {
			t.Fatal("expected invalid policy error")
		}
		if next.PolicyVersion != prev.PolicyVersion || len(next.Obligations) != len(prev.Obligations) {
			t.Fatalf("replaced valid policy with %+v", next)
		}
		incomplete := `review repo-v2 {
  runtime : concurrency {
    require semantic_analysis
  }
}`
		next, err = definition.Activate(prev, incomplete)
		if !errors.Is(err, definition.ErrConcurrencyObligations) {
			t.Fatalf("error = %v", err)
		}
		if next.PolicyVersion != "repo-v1" {
			t.Fatalf("version replaced by %q", next.PolicyVersion)
		}
	})
}

func checksFor(p definition.ReviewPolicy, dimension, subtype string) map[definition.CheckType]bool {
	out := map[definition.CheckType]bool{}
	for _, ob := range p.Obligations {
		if ob.Dimension == dimension && ob.Subtype == subtype {
			out[ob.CheckType] = true
		}
	}
	return out
}

func findDimension(p definition.ReviewPolicy, dimension string) (definition.Obligation, bool) {
	for _, ob := range p.Obligations {
		if ob.Dimension == dimension && ob.CheckType == "" {
			return ob, true
		}
	}
	return definition.Obligation{}, false
}

package analysis

import (
	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func mergeExtracted(pkg ContextPackage, model source.FactBatch) source.FactBatch {
	snap := pkg.Snapshot
	if snap.RepoID == "" {
		snap = pkg.Facts.Snapshot
	}
	out := source.FactBatch{
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Facts:         cloneFacts(pkg.Facts.Facts),
		Diagnostics:   append([]source.Diagnostic(nil), pkg.Facts.Diagnostics...),
	}
	seen := map[string]source.Fact{}
	for _, f := range out.Facts {
		seen[subjectKey(f)] = f
	}
	for _, raw := range model.Facts {
		f := raw
		f.SourceRefs = append([]review.SourceRef(nil), raw.SourceRefs...)
		var sideCode string
		var adopt []bool
		f, sideCode, adopt = assignSnapshotSide(f)
		if sideCode != "" {
			out.Diagnostics = append(out.Diagnostics, source.Diagnostic{
				Code:    sideCode,
				Path:    refPath(f),
				Message: "snapshot side assigned from the change kind",
			})
		}
		if prev, ok := seen[subjectKey(f)]; ok {
			if prev.Value.Text != f.Value.Text || prev.Certainty != f.Certainty {
				out.Diagnostics = append(out.Diagnostics, source.Diagnostic{
					Code:    "fact_conflict",
					Path:    f.Subject,
					Message: "model fact conflicts with a deterministic fact",
				})
			}
			continue
		}
		if f.Value.Type == "evidence" {
			continue
		}
		f = anchorRefs(f, pkg.Sources, adopt, &out.Diagnostics)
		if len(f.SourceRefs) == 0 {
			f.Certainty = source.CertaintyUnknown
		}
		seen[subjectKey(f)] = f
		out.Facts = append(out.Facts, f)
	}
	return out
}

func assignSnapshotSide(f source.Fact) (source.Fact, string, []bool) {
	adopt := make([]bool, len(f.SourceRefs))
	var want review.Side
	var code string
	switch {
	case f.Kind == "method" && f.Value.Type == "changed":
		want = review.SideHead
		code = review.DiagAfterNotHead
	case f.Kind == "call" && f.Value.Type == "removed":
		want = review.SideBase
		code = review.DiagBeforeNotBase
	default:
		return f, "", adopt
	}
	corrected := false
	for i := range f.SourceRefs {
		if f.SourceRefs[i].Side == want {
			continue
		}
		f.SourceRefs[i].Side = want
		adopt[i] = true
		corrected = true
	}
	if !corrected {
		return f, "", adopt
	}
	return f, code, adopt
}

func anchorRefs(f source.Fact, sources []SourceSlice, adopt []bool, diags *[]source.Diagnostic) source.Fact {
	anchored := make([]review.SourceRef, 0, len(f.SourceRefs))
	for i, ref := range f.SourceRefs {
		take := i < len(adopt) && adopt[i]
		got, code := matchSource(ref, sources, take)
		if code != "" {
			*diags = append(*diags, source.Diagnostic{
				Code:    code,
				Path:    ref.Path,
				Message: "model source ref",
			})
			continue
		}
		anchored = append(anchored, got)
	}
	f.SourceRefs = anchored
	return f
}

func matchSource(ref review.SourceRef, sources []SourceSlice, adopt bool) (review.SourceRef, string) {
	var same []SourceSlice
	for _, slice := range sources {
		if slice.Ref.Path == ref.Path && slice.Ref.Side == ref.Side {
			same = append(same, slice)
		}
	}
	if len(same) == 0 {
		return ref, definition.DiagSourceNotFound
	}
	for _, slice := range same {
		if ref.ContentHash == "" || ref.ContentHash == slice.Ref.ContentHash {
			return boundRef(slice.Ref, ref), ""
		}
	}
	if adopt && len(same) == 1 && hashOnOtherSide(ref, sources) {
		return boundRef(same[0].Ref, ref), ""
	}
	return ref, definition.DiagSourceHashMismatch
}

func hashOnOtherSide(ref review.SourceRef, sources []SourceSlice) bool {
	other := review.SideHead
	if ref.Side == review.SideHead {
		other = review.SideBase
	}
	for _, slice := range sources {
		if slice.Ref.Path == ref.Path && slice.Ref.Side == other && slice.Ref.ContentHash == ref.ContentHash {
			return true
		}
	}
	return false
}

func boundRef(slice, model review.SourceRef) review.SourceRef {
	out := slice
	if model.SymbolID != "" {
		out.SymbolID = model.SymbolID
	}
	if model.StartLine > 0 {
		out.StartLine = model.StartLine
		out.EndLine = model.EndLine
	}
	return out
}

func subjectKey(f source.Fact) string {
	return f.Type + "\x00" + f.Kind + "\x00" + f.Subject + "\x00" + f.Value.Type
}

func refPath(f source.Fact) string {
	if len(f.SourceRefs) == 0 {
		return f.Subject
	}
	return f.SourceRefs[0].Path
}

func cloneFacts(in []source.Fact) []source.Fact {
	out := make([]source.Fact, len(in))
	for i, f := range in {
		out[i] = f
		out[i].SourceRefs = append([]review.SourceRef(nil), f.SourceRefs...)
	}
	return out
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

// ErrVisitKind means RecordVisit received a kind outside visited, reviewed, and verified.
var ErrVisitKind = errors.New("VISIT_KIND_INVALID")

// RecordVisit appends one navigation event. It does not satisfy review obligations.
func (s *Service) RecordVisit(ctx context.Context, cmd VisitCommand, actor Actor) (CommandResult, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return CommandResult{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return CommandResult{}, err
	}
	switch cmd.Kind {
	case VisitVisited, VisitReviewed, VisitVerified:
	default:
		return CommandResult{}, ErrVisitKind
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return CommandResult{}, fmt.Errorf("command and session id are required")
	}
	if cmd.NodeID == "" {
		return CommandResult{}, fmt.Errorf("visit target is required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return CommandResult{}, err
	}
	if current.State == "" {
		return CommandResult{}, fmt.Errorf("session not found")
	}

	visits := make([]VisitRecord, len(current.Visits), len(current.Visits)+1)
	copy(visits, current.Visits)
	next := current
	next.Visits = append(visits, VisitRecord{
		NodeID:     cmd.NodeID,
		Lens:       cmd.Lens,
		Depth:      cmd.Depth,
		Kind:       cmd.Kind,
		Projection: cmd.Projection,
		Actor:      actor,
		Snapshot:   cmd.Snapshot,
	})
	result := CommandResult{
		CommandID: cmd.CommandID,
		Version:   current.Version + 1,
	}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashVisit(cmd),
		Result:          result,
	}
	if cmd.Snapshot != current.Snapshot {
		mut.ExpectedVersion = -1
		got, err := store.Commit(ctx, mut)
		if err == nil {
			return got, nil
		}
		if errors.Is(err, ErrIdempotencyConflict) {
			return CommandResult{}, err
		}
		return CommandResult{}, ErrStaleSnapshot
	}
	got, err := store.Commit(ctx, mut)
	if err != nil {
		return CommandResult{}, err
	}
	return got, nil
}

func payloadHashVisit(cmd VisitCommand) string {
	var b strings.Builder
	fmt.Fprintf(&b, "visit|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s",
		cmd.SessionID, cmd.NodeID, cmd.Lens, cmd.Depth, cmd.Kind, cmd.Projection,
		cmd.Snapshot.RepoID, cmd.Snapshot.BaseSHA, cmd.Snapshot.HeadSHA, cmd.Snapshot.DirtyContentHash)
	return b.String()
}

func visitedDistinct(visits []VisitRecord) int {
	seen := make(map[review.NodeID]struct{})
	for _, v := range visits {
		if v.Kind != VisitVisited || v.NodeID == "" {
			continue
		}
		seen[v.NodeID] = struct{}{}
	}
	return len(seen)
}

func deepestDepth(visits []VisitRecord) string {
	best := ""
	bestRank := -1
	for _, v := range visits {
		if v.Depth == "" {
			continue
		}
		rank := depthRank(v.Depth)
		if bestRank < 0 || rank > bestRank {
			best = v.Depth
			bestRank = rank
		}
	}
	return best
}

func depthRank(depth string) int {
	switch depth {
	case "goal", "intent":
		return 1
	case "behavior":
		return 2
	case "architecture":
		return 3
	case "implementation":
		return 4
	case "evidence", "source":
		return 5
	default:
		return 0
	}
}

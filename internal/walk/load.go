package walk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// Blob is the text of one behavior node. Err is a hash mismatch.
type Blob struct {
	Before string
	After  string
	Err    string
}

// LoadBlobs reads both sides. ErrNotFound is an empty side. Any other read error is returned.
func LoadBlobs(ctx context.Context, g review.Graph, read func(ctx context.Context, side review.Side, path string) ([]byte, error)) (map[string]Blob, error) {
	out := map[string]Blob{}
	for _, n := range g.Nodes {
		if n.Type != review.NodeTypeBehavior {
			continue
		}
		var blob Blob
		var mismatch bool
		text, bad, err := readSide(ctx, read, n.Before)
		if err != nil {
			return nil, err
		}
		blob.Before = text
		mismatch = mismatch || bad
		text, bad, err = readSide(ctx, read, n.After)
		if err != nil {
			return nil, err
		}
		blob.After = text
		if mismatch || bad {
			blob = Blob{Err: "hash mismatch"}
		}
		out[string(n.ID)] = blob
	}
	return out, nil
}

func readSide(ctx context.Context, read func(context.Context, review.Side, string) ([]byte, error), ref *review.SourceRef) (string, bool, error) {
	if ref == nil {
		return "", false, nil
	}
	body, err := read(ctx, ref.Side, ref.Path)
	if errors.Is(err, source.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if sha256Sum(body) != ref.ContentHash {
		return "", true, nil
	}
	return string(body), false, nil
}

func sha256Sum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
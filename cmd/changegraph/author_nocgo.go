//go:build !cgo

package main

import (
	"context"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
)

func authorReview(context.Context, string, string, string, string, string, string, analysis.ModelClient, int) (authorResult, error) {
	return authorResult{}, &cli.Error{
		Exit:            cli.ExitFailed,
		Code:            "CGO_REQUIRED",
		Description:     "the Java review needs a binary built with CGO",
		SuggestedAction: "rebuild changegraph with CGO_ENABLED=1 and a C compiler",
	}
}

type authorResult struct {
	Base       string `json:"base"`
	Head       string `json:"head"`
	Nodes      int    `json:"nodes"`
	Files      int    `json:"files"`
	Annotation string `json:"annotation"`
	Version    int64  `json:"version"`
}

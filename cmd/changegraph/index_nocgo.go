//go:build !cgo

package main

import (
	"github.com/jedrz/changegraph/internal/cli"
	"github.com/spf13/cobra"
)

func indexCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "index",
		Short: "Index Java files changed between two git revisions",
		RunE: func(*cobra.Command, []string) error {
			return &cli.Error{
				Exit:            cli.ExitFailed,
				Code:            "CGO_REQUIRED",
				Description:     "the Java index needs a binary built with CGO",
				SuggestedAction: "rebuild changegraph with CGO_ENABLED=1 and a C compiler",
			}
		},
	}
}

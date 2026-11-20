package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/spf13/cobra"
)

// releaseVersion is the packaged version. Development builds keep the placeholder.
// A release build replaces it with -X main.releaseVersion.
var releaseVersion = "0.0.0-dev"

func version() string {
	return releaseVersion
}

func main() {
	root := newRootCommand()
	root.SilenceErrors = true
	root.SilenceUsage = true
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := root.ExecuteContext(ctx)
	if err == nil {
		return
	}
	code := cli.ExitUsage
	var ee *cli.Error
	if errors.As(err, &ee) && ee != nil {
		if ee.Exit != 0 {
			code = ee.Exit
		}
		fmt.Fprintln(os.Stderr, ee.Error())
	} else {
		fmt.Fprintln(os.Stderr, err.Error())
	}
	os.Exit(code)
}

func versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the development version",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), version())
		},
	}
}

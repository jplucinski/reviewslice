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

// version is the development placeholder until release packaging (T51).
func version() string {
	return "0.0.0-dev"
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

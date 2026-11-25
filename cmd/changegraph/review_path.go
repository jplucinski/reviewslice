package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

type sessionState int

const (
	sessionMissing sessionState = iota
	sessionReadable
	sessionBroken
)

type reviewStep int

const (
	stepUsage reviewStep = iota
	stepBrokenSession
	stepAsk
	stepOpen
	stepAnalyze
)

func reviewDecision(terminal bool, state sessionState, answer string, hasAnswer bool) reviewStep {
	if !terminal {
		return stepUsage
	}
	switch state {
	case sessionMissing:
		return stepAnalyze
	case sessionBroken:
		return stepBrokenSession
	case sessionReadable:
		if !hasAnswer {
			return stepAsk
		}
		switch answer {
		case "t", "tak", "y", "yes":
			return stepAnalyze
		case "n", "nie", "no", "":
			return stepOpen
		default:
			return stepAsk
		}
	default:
		return stepUsage
	}
}

func promptReview(terminal bool, state sessionState, in io.Reader, errOut io.Writer) (reviewStep, error) {
	hasAnswer := false
	answer := ""
	reader := bufio.NewReader(in)
	for {
		step := reviewDecision(terminal, state, answer, hasAnswer)
		if step != stepAsk {
			return step, nil
		}
		if _, err := io.WriteString(errOut, "Nowa analiza? [t/n] "); err != nil {
			return 0, err
		}
		line, err := reader.ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(line))
		hasAnswer = true
		if err != nil {
			next := reviewDecision(terminal, state, answer, true)
			if next != stepAsk {
				return next, nil
			}
			return 0, err
		}
	}
}

var stdinIsTerminal = stdinIsCharDevice

func stdinIsCharDevice() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func classifySession(dir string) (sessionState, error) {
	body, err := os.ReadFile(filepath.Join(dir, cliSessionFile))
	if err != nil {
		if os.IsNotExist(err) {
			return sessionMissing, nil
		}
		return sessionBroken, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "SESSION_NOT_FOUND",
			Description:     "no local session",
			SuggestedAction: "run changegraph analyze",
		}
	}
	var saved struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(body, &saved) != nil || saved.SessionID == "" {
		return sessionBroken, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "SESSION_NOT_FOUND",
			Description:     "local session file is unreadable",
			SuggestedAction: "run changegraph analyze",
		}
	}
	return sessionReadable, nil
}

func runBareReview(cmd *cobra.Command, _ []string) error {
	dir, err := mcpStateDir(cmd)
	if err != nil {
		return err
	}
	if !stdinIsTerminal() {
		return usageError()
	}
	state, sessionErr := classifySession(dir)
	step, err := promptReview(true, state, cmd.InOrStdin(), cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	switch step {
	case stepUsage:
		return usageError()
	case stepBrokenSession:
		return sessionErr
	case stepOpen:
		return invokeReview(cmd, "tui")
	case stepAnalyze:
		if err := invokeReview(cmd, "analyze"); err != nil {
			return err
		}
		return invokeReview(cmd, "tui")
	default:
		return usageError()
	}
}

func usageError() error {
	return &cli.Error{
		Exit:            cli.ExitUsage,
		Code:            "USAGE",
		Description:     "expected a subcommand",
		SuggestedAction: "run changegraph --help",
	}
}

func invokeReview(root *cobra.Command, name string) error {
	child, _, err := root.Find([]string{name})
	if err != nil {
		return err
	}
	child.SetContext(root.Context())
	child.SetOut(root.OutOrStdout())
	child.SetErr(root.ErrOrStderr())
	child.SetIn(root.InOrStdin())
	root.PersistentFlags().VisitAll(func(flag *pflag.Flag) {
		if child.Flags().Lookup(flag.Name) == nil {
			child.Flags().AddFlag(flag)
		}
	})
	if name == "tui" {
		for _, flagName := range []string{"base", "head"} {
			value, flagErr := root.Flags().GetString(flagName)
			if flagErr != nil {
				return flagErr
			}
			if flagErr = child.Flags().Set(flagName, value); flagErr != nil {
				return flagErr
			}
		}
	}
	if child.RunE == nil {
		return &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "USAGE",
			Description:     name + " is not runnable",
			SuggestedAction: "run changegraph --help",
		}
	}
	return child.RunE(child, nil)
}

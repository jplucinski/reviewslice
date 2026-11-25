package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/spf13/cobra"
)

func TestReviewDecision(t *testing.T) {
	yes := []string{"t", "tak", "y", "yes"}
	no := []string{"n", "nie", "no", ""}
	for _, answer := range yes {
		got := reviewDecision(true, sessionReadable, answer, true)
		if got != stepAnalyze {
			t.Fatalf("yes %q -> %v", answer, got)
		}
	}
	for _, answer := range no {
		got := reviewDecision(true, sessionReadable, answer, true)
		if got != stepOpen {
			t.Fatalf("no %q -> %v", answer, got)
		}
	}
	if got := reviewDecision(true, sessionReadable, "later", true); got != stepAsk {
		t.Fatalf("again %v", got)
	}
	if got := reviewDecision(true, sessionReadable, "", false); got != stepAsk {
		t.Fatalf("first ask %v", got)
	}
	if got := reviewDecision(true, sessionMissing, "n", true); got != stepAnalyze {
		t.Fatalf("missing %v", got)
	}
	if got := reviewDecision(true, sessionBroken, "t", true); got != stepBrokenSession {
		t.Fatalf("broken %v", got)
	}
	if got := reviewDecision(false, sessionReadable, "t", true); got != stepUsage {
		t.Fatalf("not a terminal %v", got)
	}
	if got := reviewDecision(false, sessionMissing, "", false); got != stepUsage {
		t.Fatalf("not a terminal, no session %v", got)
	}
}

func TestPromptReview(t *testing.T) {
	var errOut bytes.Buffer
	step, err := promptReview(true, sessionReadable, strings.NewReader("foo\nTak\n"), &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if step != stepAnalyze {
		t.Fatalf("step %v", step)
	}
	if errOut.String() != "Nowa analiza? [t/n] Nowa analiza? [t/n] " {
		t.Fatalf("prompts %q", errOut.String())
	}

	errOut.Reset()
	step, err = promptReview(true, sessionReadable, strings.NewReader("\n"), &errOut)
	if err != nil || step != stepOpen {
		t.Fatalf("empty %v %v", step, err)
	}

	errOut.Reset()
	step, err = promptReview(true, sessionMissing, strings.NewReader(""), &errOut)
	if err != nil || step != stepAnalyze || errOut.Len() != 0 {
		t.Fatalf("missing %v %v %q", step, err, errOut.String())
	}

	errOut.Reset()
	step, err = promptReview(false, sessionReadable, strings.NewReader("t\n"), &errOut)
	if err != nil || step != stepUsage || errOut.Len() != 0 {
		t.Fatalf("usage %v %v %q", step, err, errOut.String())
	}

	errOut.Reset()
	_, err = promptReview(true, sessionReadable, strings.NewReader("later"), &errOut)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("closed stdin %v", err)
	}
	if errOut.String() != "Nowa analiza? [t/n] " {
		t.Fatalf("one prompt %q", errOut.String())
	}
}

func TestBareReviewWiring(t *testing.T) {
	t.Run("not a terminal", func(t *testing.T) {
		root, calls := bareRootDir(t, false, "", filepath.Join(t.TempDir(), "missing-state"))
		err := root.Execute()
		assertUsage(t, err)
		if len(*calls) != 0 {
			t.Fatalf("calls %v", *calls)
		}
		if _, statErr := os.Stat(root.Flags().Lookup("state-dir").Value.String()); statErr == nil || !os.IsNotExist(statErr) {
			if statErr == nil {
				t.Fatal("state dir was created without a terminal")
			}
			t.Fatalf("state dir stat: %v", statErr)
		}
	})
	t.Run("not a terminal, broken session", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, cliSessionFile), []byte(`{"sessionId":""}`), 0o600); err != nil {
			t.Fatal(err)
		}
		root, calls := bareRootDir(t, false, "", dir)
		err := root.Execute()
		assertUsage(t, err)
		if len(*calls) != 0 {
			t.Fatalf("calls %v", *calls)
		}
		if strings.Contains(root.ErrOrStderr().(*bytes.Buffer).String(), "Nowa analiza?") {
			t.Fatal("prompted without a terminal")
		}
	})
	t.Run("missing session", func(t *testing.T) {
		root, calls := bareRoot(t, true, "")
		err := root.Execute()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(*calls, ",") != "analyze,tui" {
			t.Fatalf("calls %v", *calls)
		}
		if strings.Contains(root.ErrOrStderr().(*bytes.Buffer).String(), "Nowa analiza?") {
			t.Fatal("prompted without a session")
		}
	})
	t.Run("open stored", func(t *testing.T) {
		root, calls := bareRoot(t, true, "{\"sessionId\":\"s1\"}\n")
		root.SetIn(strings.NewReader(" Nie \n"))
		err := root.Execute()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(*calls, ",") != "tui" {
			t.Fatalf("calls %v", *calls)
		}
	})
	t.Run("new analysis", func(t *testing.T) {
		root, calls := bareRoot(t, true, "{\"sessionId\":\"s1\"}")
		root.SetIn(strings.NewReader("foo\nYES\n"))
		err := root.Execute()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(*calls, ",") != "analyze,tui" {
			t.Fatalf("calls %v", *calls)
		}
		got := root.ErrOrStderr().(*bytes.Buffer).String()
		if got != "Nowa analiza? [t/n] Nowa analiza? [t/n] " {
			t.Fatalf("prompts %q", got)
		}
	})
	t.Run("broken session", func(t *testing.T) {
		root, calls := bareRoot(t, true, "{\"sessionId\":\"\"}")
		err := root.Execute()
		var ee *cli.Error
		if !errors.As(err, &ee) || ee.Code != "SESSION_NOT_FOUND" || ee.Description != "local session file is unreadable" {
			t.Fatalf("err %v", err)
		}
		if len(*calls) != 0 || strings.Contains(ee.Error(), "Nowa analiza?") {
			t.Fatalf("calls %v err %v", *calls, err)
		}
	})
	t.Run("analyze failure skips tui", func(t *testing.T) {
		root, calls := bareRoot(t, true, "")
		analyze, _, findErr := root.Find([]string{"analyze"})
		if findErr != nil {
			t.Fatal(findErr)
		}
		analyze.RunE = func(*cobra.Command, []string) error {
			*calls = append(*calls, "analyze")
			return errors.New("analyze failed")
		}
		err := root.Execute()
		if err == nil || err.Error() != "analyze failed" || strings.Join(*calls, ",") != "analyze" {
			t.Fatalf("err %v calls %v", err, *calls)
		}
	})
	t.Run("range flags reach tui", func(t *testing.T) {
		dir := t.TempDir()
		root := newRootCommand()
		var stderr bytes.Buffer
		root.SetOut(io.Discard)
		root.SetErr(&stderr)
		root.SetArgs([]string{"--state-dir", dir, "--base", "abc", "--head", "def"})
		restore := stdinIsTerminal
		stdinIsTerminal = func() bool { return true }
		t.Cleanup(func() { stdinIsTerminal = restore })
		var base, head string
		tui, _, findErr := root.Find([]string{"tui"})
		if findErr != nil {
			t.Fatal(findErr)
		}
		tui.RunE = func(cmd *cobra.Command, _ []string) error {
			var flagErr error
			base, flagErr = cmd.Flags().GetString("base")
			if flagErr != nil {
				return flagErr
			}
			head, flagErr = cmd.Flags().GetString("head")
			return flagErr
		}
		analyze, _, findErr := root.Find([]string{"analyze"})
		if findErr != nil {
			t.Fatal(findErr)
		}
		analyze.RunE = func(*cobra.Command, []string) error { return nil }
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if base != "abc" || head != "def" {
			t.Fatalf("range %s %s", base, head)
		}
	})
}

func TestNamedCommandsDoNotAsk(t *testing.T) {
	root := newRootCommand()
	var stderr bytes.Buffer
	root.SetOut(io.Discard)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader("t\n"))
	root.SetArgs([]string{"init", "--repo", t.TempDir()})
	err := root.Execute()
	if err == nil {
		t.Fatal("expected init to reject a non-repository")
	}
	if strings.Contains(err.Error(), "Nowa analiza?") || strings.Contains(stderr.String(), "Nowa analiza?") {
		t.Fatalf("asked %v %s", err, stderr.String())
	}
}

func bareRoot(t *testing.T, terminal bool, session string) (*cobra.Command, *[]string) {
	t.Helper()
	return bareRootDir(t, terminal, session, t.TempDir())
}

func bareRootDir(t *testing.T, terminal bool, session string, dir string) (*cobra.Command, *[]string) {
	t.Helper()
	if session != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, cliSessionFile), []byte(session), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root := newRootCommand()
	var stderr bytes.Buffer
	root.SetOut(io.Discard)
	root.SetErr(&stderr)
	root.SetArgs([]string{"--state-dir", dir})
	restore := stdinIsTerminal
	stdinIsTerminal = func() bool { return terminal }
	t.Cleanup(func() { stdinIsTerminal = restore })
	calls := make([]string, 0)
	for _, name := range []string{"analyze", "tui"} {
		child, _, err := root.Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		commandName := name
		child.RunE = func(*cobra.Command, []string) error {
			calls = append(calls, commandName)
			return nil
		}
	}
	return root, &calls
}

func assertUsage(t *testing.T, err error) {
	t.Helper()
	var ee *cli.Error
	if !errors.As(err, &ee) || ee.Exit != cli.ExitUsage || ee.Code != "USAGE" || ee.Description != "expected a subcommand" || ee.SuggestedAction != "run changegraph --help" {
		t.Fatalf("usage %v", err)
	}
}
package main

import (
	"errors"
	"io"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
)

func TestReviewCommandsNeedSession(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"tui", "agent"} {
		root := newRootCommand()
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs([]string{name, "--state-dir", dir})
		err := root.Execute()
		var ee *cli.Error
		if !errors.As(err, &ee) || ee.Code != "SESSION_NOT_FOUND" {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

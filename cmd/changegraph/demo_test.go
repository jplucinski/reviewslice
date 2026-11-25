package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/tui"
	"github.com/jedrz/changegraph/internal/walk"
)

func TestDemoHelp(t *testing.T) {
	var out bytes.Buffer
	root := newRootCommand()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"demo", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "changegraph demo") || !strings.Contains(out.String(), "prepared review screen") {
		t.Fatalf("help %s", out.String())
	}
}

func TestDemoScreen(t *testing.T) {
	g, blobs := walk.DemoReview()
	m := tui.NewReview(g, blobs)
	body := m.View().Content
	if !strings.Contains(body, "Checkout zapisuje kwotę") || !strings.Contains(body, "Order.java") || !strings.Contains(body, "int total") {
		t.Fatalf("opening %s", body)
	}
}
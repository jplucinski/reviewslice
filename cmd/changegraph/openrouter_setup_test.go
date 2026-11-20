package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/openrouter"
	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/cli"
)

func TestReviewCredentialsEnvSkipsTheFile(t *testing.T) {
	t.Setenv(envAPIKey, "env-key")
	t.Setenv(envModel, "env-model")
	dir := t.TempDir()
	key, model, err := reviewCredentials(context.Background(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if key != "env-key" || model != "env-model" {
		t.Fatalf("key %q model %q", key, model)
	}
	if _, err := os.Stat(filepath.Join(dir, "openrouter.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("env was copied: %v", err)
	}
}

func TestReviewCredentialsReadsTheFile(t *testing.T) {
	t.Setenv(envAPIKey, "")
	t.Setenv(envModel, "")
	dir := t.TempDir()
	if err := openrouter.Save(dir, openrouter.File{APIKey: "file-key", Model: "file-model"}); err != nil {
		t.Fatal(err)
	}
	key, model, err := reviewCredentials(context.Background(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if key != "file-key" || model != "file-model" {
		t.Fatalf("key %q model %q", key, model)
	}
	client, name, _, err := providerClientFrom(key, model)
	if err != nil || name != "file-model" {
		t.Fatalf("client model %q %v", name, err)
	}
	if _, ok := client.(offlineModel); ok {
		t.Fatal("file credentials used the offline client")
	}
}

func TestReviewCredentialsSecondRunKeepsTheSavedKey(t *testing.T) {
	t.Setenv(envAPIKey, "")
	t.Setenv(envModel, "env-model")
	dir := t.TempDir()
	if err := openrouter.Save(dir, openrouter.File{APIKey: "sk-once"}); err != nil {
		t.Fatal(err)
	}
	key, model, err := reviewCredentials(context.Background(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if key != "sk-once" || model != "env-model" {
		t.Fatalf("second run key %q model %q", key, model)
	}
}

func TestAgentCredentialsDoNotPrompt(t *testing.T) {
	t.Setenv(envAPIKey, "")
	t.Setenv(envModel, "")
	dir := t.TempDir()
	key, model, err := reviewCredentials(context.Background(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" || model != "" {
		t.Fatalf("agent invented key %q model %q", key, model)
	}
	if _, err := os.Stat(filepath.Join(dir, "openrouter.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("agent created the file: %v", err)
	}
}

func TestProviderClientFromMissingValueDoesNotSend(t *testing.T) {
	client, name, _, err := providerClientFrom("sk", "")
	if err != nil || name != "unconfigured" {
		t.Fatalf("name %q %v", name, err)
	}
	_, err = client.Analyze(context.Background(), analysis.Request{})
	if !errors.Is(err, analysis.ErrNotSent) {
		t.Fatalf("sent %v", err)
	}
	client, name, _, err = providerClientFrom("", "some-model")
	if err != nil || name != "some-model" {
		t.Fatalf("name %q %v", name, err)
	}
	_, err = client.Analyze(context.Background(), analysis.Request{})
	if !errors.Is(err, analysis.ErrNotSent) {
		t.Fatalf("sent %v", err)
	}
}

func TestReviewCredentialsRejectsABrokenFile(t *testing.T) {
	t.Setenv(envAPIKey, "")
	t.Setenv(envModel, "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openrouter.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := reviewCredentials(context.Background(), dir, false)
	var cliErr *cli.Error
	if !errors.As(err, &cliErr) || cliErr.Code != "OPENROUTER" || cliErr.Exit != cli.ExitFailed {
		t.Fatalf("err %v", err)
	}
}

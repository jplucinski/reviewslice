package openrouter

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadMissingFile(t *testing.T) {
	got, err := Load(t.TempDir())
	if err != nil || got != (File{}) {
		t.Fatalf("missing file: %+v %v", got, err)
	}
}

func TestLoadRejectsBrokenJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openrouter.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("broken json was accepted")
	}
}

func TestSaveKeepsTheOtherField(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, File{APIKey: "sk", Model: "old"}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got.Model = "new"
	if err := Save(dir, got); err != nil {
		t.Fatal(err)
	}
	got, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.APIKey != "sk" || got.Model != "new" {
		t.Fatalf("fields %+v", got)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "openrouter-*.json"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temp files %v %v", matches, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "openrouter.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %o", info.Mode().Perm())
		}
	}
}

func TestResolvePrefersEnvPerField(t *testing.T) {
	key, model, keyEnv, modelEnv := Resolve("env-key", "", File{APIKey: "file-key", Model: "file-model"})
	if key != "env-key" || !keyEnv || model != "file-model" || modelEnv {
		t.Fatalf("key %q env %v model %q env %v", key, keyEnv, model, modelEnv)
	}
	key, model, keyEnv, modelEnv = Resolve("", "env-model", File{APIKey: "file-key", Model: "file-model"})
	if key != "file-key" || keyEnv || model != "env-model" || !modelEnv {
		t.Fatalf("key %q env %v model %q env %v", key, keyEnv, model, modelEnv)
	}
}

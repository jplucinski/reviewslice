# OpenRouter Setup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** When the OpenRouter token or model is missing, `changegraph tui` asks on a card before the deck and stores the answer in the state directory; the next run does not ask, and `agent` only reads that file.

**Architecture:** `internal/adapters/openrouter` owns the JSON file and the models GET. `internal/tui` owns the two cards and calls injected save and list functions. `cmd/changegraph` resolves env, then the file, then (only for `tui`) the cards, and passes the chosen key and model into the existing author path. `openrouter.New` stays the chat client and is not used for the list.

**Tech Stack:** Go, Bubble Tea v2 (`charm.land/bubbletea/v2`), existing `net/http` OpenRouter adapter, `httptest` on loopback.

## Global Constraints

- Token and model resolve separately: non-empty env, else non-empty file field, else a card. The card exists only in `tui`.
- Env wins and is not copied into the file. The variables stay `CHANGEGRAPH_OPENROUTER_API_KEY` and `CHANGEGRAPH_OPENROUTER_MODEL`.
- The file is `openrouter.json` in the state directory (`--state-dir`, otherwise `.changegraph` next to the repo). Mode `0600`. A missing file or an empty field is a missing value. Saving one field does not clear the other. The write is atomic.
- `agent` has no card. A missing token or model keeps the base graph, `q-annotation` whose summary starts with `unconfigured`, and exit code 0. Chat HTTP is not sent.
- Cards run before `authorReview`.
- Token card: one masked field. Enter with non-empty text saves `apiKey` and continues. Empty Enter or Esc saves nothing; the deck still opens and the annotation starts with `unconfigured`.
- Model card: only when a token already exists and the model is empty. `GET` with `Authorization: Bearer <token>`. The URL is the chat endpoint's host plus the path `/api/v1/models`. The default chat endpoint stays `https://openrouter.ai/api/v1/chat/completions`, so the default list is `https://openrouter.ai/api/v1/models`. `CHANGEGRAPH_OPENROUTER_ENDPOINT` changes the host for the list too. Allowed hosts stay `openrouter.ai` (https only) and loopback `127.0.0.1` or `localhost` (http or https).
- A row is the model `id`. Typed text filters by case-sensitive substring of that id. Up and down move the selection. Enter saves `model` and opens the deck. Esc does not save the model; the deck opens, the annotation starts with `unconfigured`, and the token stays in the file.
- A list failure (network, 401, empty, or unreadable body) shows that error. Esc opens the deck without a model. When the token came from the file or the card, Enter returns to the token card and the next save replaces `apiKey`. When the token came from env, Enter does not write the file, and the card says `odrzucony został klucz ze środowiska`.
- `openrouter.New` still requires a key and a model together. The list does not go through `New`.
- Doctor and logs do not print `apiKey`. `diagnosticConfig` and its redactor stay unchanged. Do not add `openrouter.json` to doctor output.
- Out of scope: changing the endpoint from a card, a favorites list, replacing a saved token while env already supplies one, a live test against openrouter.ai.
- Do not stage unrelated dirty files (`build/release.md`, `cmd/changegraph/main.go`, `docs/contexts/T60.json`, `docs/contexts/T60/01-main.md`, `internal/tui/actions_registry.go`, `internal/tui/help.go`, `internal/tui/help_test.go`, `internal/tui/keymap.go`, `internal/tui/keymap_test.go`, `.github/workflows/release.yml`, `.goreleaser.yaml`, `build/packaging/`, `build/release-manifest.schema.json`, `cmd/changegraph/index_test.go`, `cmd/changegraph/review_test.go`).

---

### Task 1: OpenRouter file

**Files:**
- Create: `internal/adapters/openrouter/file.go`
- Test: `internal/adapters/openrouter/file_test.go`

**Interfaces:**
- Consumes: nothing
- Produces:
  - `type File struct { APIKey string \`json:"apiKey"\`; Model string \`json:"model"\` }`
  - `func Load(dir string) (File, error)`
  - `func Save(dir string, file File) error`
  - `func Resolve(envKey, envModel string, file File) (key, model string, keyFromEnv, modelFromEnv bool)`

- [ ] **Step 1: Write the failing test**

Create `internal/adapters/openrouter/file_test.go`:

```go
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
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/adapters/openrouter -count=1 -run 'TestLoad|TestSave|TestResolve'`

Expected: FAIL to compile, `Load` and `Save` and `Resolve` are undefined.

- [ ] **Step 3: Write the minimal implementation**

Create `internal/adapters/openrouter/file.go`:

```go
package openrouter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// File is the local OpenRouter token and model.
// An empty field is a missing value.
type File struct {
	APIKey string `json:"apiKey"`
	Model  string `json:"model"`
}

// Load reads openrouter.json. A missing file is an empty File and a nil error.
func Load(dir string) (File, error) {
	body, err := os.ReadFile(filepath.Join(dir, "openrouter.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{}, nil
		}
		return File{}, err
	}
	var file File
	if err := json.Unmarshal(body, &file); err != nil {
		return File{}, err
	}
	return file, nil
}

// Save writes both fields atomically and does not invent values the caller left empty.
// On Windows, rename cannot replace an existing file, so a failed rename removes the destination and retries once.
func Save(dir string, file File) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	body, err := json.Marshal(file)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "openrouter-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	final := filepath.Join(dir, "openrouter.json")
	if err := os.Rename(tmpName, final); err != nil {
		os.Remove(final)
		if err2 := os.Rename(tmpName, final); err2 != nil {
			os.Remove(tmpName)
			return err2
		}
	}
	return nil
}

// Resolve picks each value from env when that env string is non-empty, otherwise from the file.
// It does not write the file.
func Resolve(envKey, envModel string, file File) (key, model string, keyFromEnv, modelFromEnv bool) {
	if envKey != "" {
		key, keyFromEnv = envKey, true
	} else {
		key = file.APIKey
	}
	if envModel != "" {
		model, modelFromEnv = envModel, true
	} else {
		model = file.Model
	}
	return key, model, keyFromEnv, modelFromEnv
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/adapters/openrouter -count=1 -run 'TestLoad|TestSave|TestResolve'`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/adapters/openrouter/file.go internal/adapters/openrouter/file_test.go
git commit -m "$(cat <<'EOF'
Store the OpenRouter key and model beside the session.

EOF
)"
```

---

### Task 2: Model list

**Files:**
- Create: `internal/adapters/openrouter/models.go`
- Test: `internal/adapters/openrouter/models_test.go`

**Interfaces:**
- Consumes: `allowEndpoint` and `defaultEndpoint` in `internal/adapters/openrouter/client.go`
- Produces:
  - `func ModelsURL(chatEndpoint string) (string, error)`
  - `func ListModels(ctx context.Context, chatEndpoint, apiKey string, client *http.Client) ([]string, error)`

- [ ] **Step 1: Write the failing test**

Create `internal/adapters/openrouter/models_test.go`:

```go
package openrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelsURLUsesTheChatHost(t *testing.T) {
	got, err := ModelsURL("")
	if err != nil || got != "https://openrouter.ai/api/v1/models" {
		t.Fatalf("default %q %v", got, err)
	}
	got, err = ModelsURL("https://openrouter.ai/api/v1/chat/completions")
	if err != nil || got != "https://openrouter.ai/api/v1/models" {
		t.Fatalf("chat %q %v", got, err)
	}
	got, err = ModelsURL("http://127.0.0.1:9/api/v1/chat/completions")
	if err != nil || got != "http://127.0.0.1:9/api/v1/models" {
		t.Fatalf("loopback %q %v", got, err)
	}
	if _, err := ModelsURL("https://evil.example/api/v1/chat/completions"); err == nil {
		t.Fatal("foreign host was accepted")
	}
}

func TestListModelsReadsIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/models" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a/b"},{"id":""},{"id":"c"}]}`))
	}))
	t.Cleanup(srv.Close)
	ids, err := ListModels(context.Background(), srv.URL+"/api/v1/chat/completions", "sk", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "a/b,c" {
		t.Fatalf("ids %v", ids)
	}
}

func TestListModelsRejectsFailures(t *testing.T) {
	cases := []struct {
		name string
		code int
		body string
		want string
	}{
		{name: "unauthorized", code: http.StatusUnauthorized, body: `{"error":"no"}`, want: "401"},
		{name: "empty", code: http.StatusOK, body: `{"data":[]}`, want: "empty"},
		{name: "broken", code: http.StatusOK, body: `{`, want: "unreadable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)
			_, err := ListModels(context.Background(), srv.URL+"/v1/chat/completions", "sk", srv.Client())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err %v", err)
			}
			if strings.Contains(err.Error(), "sk") {
				t.Fatalf("error contains the token: %v", err)
			}
		})
	}
}

func TestNewStillRequiresKeyAndModel(t *testing.T) {
	client := &http.Client{}
	if _, err := New(Config{APIKey: "sk"}, client); err == nil {
		t.Fatal("model was optional")
	}
	if _, err := New(Config{Model: "m"}, client); err == nil {
		t.Fatal("key was optional")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/adapters/openrouter -count=1 -run 'TestModelsURL|TestListModels|TestNewStillRequires'`

Expected: FAIL to compile, `ModelsURL` and `ListModels` are undefined. `TestNewStillRequires` can pass before the new functions exist; the package must still fail this command because the other tests do not compile.

- [ ] **Step 3: Write the minimal implementation**

Create `internal/adapters/openrouter/models.go`:

```go
package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// ModelsURL is the chat endpoint's scheme and host with the path /api/v1/models.
// An empty chat endpoint uses the default chat URL. The host rules are allowEndpoint.
func ModelsURL(chatEndpoint string) (string, error) {
	if chatEndpoint == "" {
		chatEndpoint = defaultEndpoint
	}
	if err := allowEndpoint(chatEndpoint); err != nil {
		return "", err
	}
	u, err := url.Parse(chatEndpoint)
	if err != nil {
		return "", err
	}
	u.Path = "/api/v1/models"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

// ListModels GETs model ids. It does not use New, so a model name is not required.
func ListModels(ctx context.Context, chatEndpoint, apiKey string, client *http.Client) ([]string, error) {
	if client == nil {
		return nil, errors.New("models: client")
	}
	if apiKey == "" {
		return nil, errors.New("models: token")
	}
	endpoint, err := ModelsURL(chatEndpoint)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models: %d", resp.StatusCode)
	}
	var decoded struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, errors.New("models: unreadable")
	}
	ids := make([]string, 0, len(decoded.Data))
	for _, item := range decoded.Data {
		if item.ID != "" {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("models: empty")
	}
	return ids, nil
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/adapters/openrouter -count=1 -run 'TestModelsURL|TestListModels|TestNewStillRequires'`

Expected: PASS. Also run `go test ./internal/adapters/openrouter -count=1` and expect PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/adapters/openrouter/models.go internal/adapters/openrouter/models_test.go
git commit -m "$(cat <<'EOF'
List OpenRouter models from the chat endpoint host.

EOF
)"
```

---

### Task 3: Setup cards

**Files:**
- Create: `internal/tui/setup.go`
- Test: `internal/tui/setup_test.go`

**Interfaces:**
- Consumes: nothing from Task 1 or Task 2. The list and the save functions are injected.
- Produces:
  - `type ListFunc func(context.Context, string) ([]string, error)`
  - `type SetupInput struct { Ctx context.Context; Key, Model string; KeyFromEnv bool; List ListFunc; SaveKey func(string) error; SaveModel func(string) error }`
  - `func NewSetup(in SetupInput) SetupModel`
  - `func (SetupModel) Key() string`
  - `func (SetupModel) ChosenModel() string`
  - `func (SetupModel) Done() bool`
  - Bubble Tea `Init`, `Update`, and `View`

- [ ] **Step 1: Write the failing test**

Create `internal/tui/setup_test.go`:

```go
package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSetupTokenEnterSavesAndMasks(t *testing.T) {
	var saved []string
	m := NewSetup(SetupInput{SaveKey: func(v string) error {
		saved = append(saved, v)
		return nil
	}, List: func(context.Context, string) ([]string, error) {
		return []string{"openai/gpt-test"}, nil
	}})
	if m.Init() != nil {
		t.Fatal("list started without a token")
	}
	m = typeSetup(t, m, "sk-secret")
	if strings.Contains(m.View().Content, "sk-secret") || !strings.Contains(m.View().Content, "*********") {
		t.Fatalf("mask %q", m.View().Content)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if len(saved) != 1 || saved[0] != "sk-secret" || cmd == nil {
		t.Fatalf("saved %v cmd %v", saved, cmd != nil)
	}
	msg := cmd()
	next, _ = m.Update(msg)
	m = next.(SetupModel)
	if !strings.Contains(m.View().Content, "openai/gpt-test") {
		t.Fatalf("list %q", m.View().Content)
	}
}

func TestSetupEmptyEnterAndEscSaveNothing(t *testing.T) {
	called := false
	save := func(string) error { called = true; return nil }
	m := NewSetup(SetupInput{SaveKey: save})
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if !m.Done() || m.Key() != "" || called {
		t.Fatalf("empty enter done %v key %q called %v", m.Done(), m.Key(), called)
	}
	m = NewSetup(SetupInput{Key: "sk", SaveModel: save, List: func(context.Context, string) ([]string, error) {
		return []string{"m"}, nil
	}})
	msg := m.Init()()
	next, _ = m.Update(msg)
	m = next.(SetupModel)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(SetupModel)
	if !m.Done() || m.ChosenModel() != "" || m.Key() != "sk" || called {
		t.Fatalf("esc done %v model %q key %q called %v", m.Done(), m.ChosenModel(), m.Key(), called)
	}
}

func TestSetupEnterSavesTheFilteredModel(t *testing.T) {
	var saved string
	m := NewSetup(SetupInput{
		Key: "sk",
		List: func(context.Context, string) ([]string, error) {
			return []string{"alpha", "beta"}, nil
		},
		SaveModel: func(v string) error { saved = v; return nil },
	})
	next, _ := m.Update(m.Init()())
	m = next.(SetupModel)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(SetupModel)
	if !strings.Contains(m.View().Content, "> beta") {
		t.Fatalf("down %q", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = next.(SetupModel)
	if !strings.Contains(m.View().Content, "> alpha") {
		t.Fatalf("up %q", m.View().Content)
	}
	m = typeSetup(t, m, "b")
	if strings.Contains(m.View().Content, "alpha") || !strings.Contains(m.View().Content, "> beta") {
		t.Fatalf("filter %q", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if !m.Done() || m.ChosenModel() != "beta" || saved != "beta" {
		t.Fatalf("chosen %q saved %q done %v", m.ChosenModel(), saved, m.Done())
	}
}

func TestSetupListUnauthorizedReturnsToTheTokenCard(t *testing.T) {
	var keys []string
	m := NewSetup(SetupInput{
		Key: "file-key",
		List: func(context.Context, string) ([]string, error) {
			return nil, errors.New("models: 401")
		},
		SaveKey: func(v string) error { keys = append(keys, v); return nil },
		SaveModel: func(string) error { t.Fatal("model was saved"); return nil },
	})
	next, _ := m.Update(m.Init()())
	m = next.(SetupModel)
	if !strings.Contains(m.View().Content, "401") {
		t.Fatalf("error %q", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if m.Done() || !strings.Contains(m.View().Content, "Token") {
		t.Fatalf("back to token: done %v view %q", m.Done(), m.View().Content)
	}
	m = typeSetup(t, m, "sk-new")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if len(keys) != 1 || keys[0] != "sk-new" || cmd == nil {
		t.Fatalf("replaced %v", keys)
	}
}

func TestSetupEnvKeyFailureDoesNotWrite(t *testing.T) {
	m := NewSetup(SetupInput{
		Key:        "env-key",
		KeyFromEnv: true,
		List: func(context.Context, string) ([]string, error) {
			return nil, errors.New("models: 401")
		},
		SaveKey:   func(string) error { t.Fatal("env key was written"); return nil },
		SaveModel: func(string) error { t.Fatal("model was saved"); return nil },
	})
	next, _ := m.Update(m.Init()())
	m = next.(SetupModel)
	if !strings.Contains(m.View().Content, "odrzucony został klucz ze środowiska") {
		t.Fatalf("view %q", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	if m.Done() || strings.Contains(m.View().Content, "Token") {
		t.Fatalf("enter changed the env failure: done %v view %q", m.Done(), m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(SetupModel)
	if !m.Done() || m.ChosenModel() != "" || m.Key() != "env-key" {
		t.Fatalf("esc %+v", m.Key())
	}
}

func typeSetup(t *testing.T, m SetupModel, text string) SetupModel {
	t.Helper()
	for _, r := range text {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(SetupModel)
	}
	return m
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/tui -count=1 -run TestSetup`

Expected: FAIL to compile, `SetupInput` and `NewSetup` are undefined.

- [ ] **Step 3: Write the minimal implementation**

Create `internal/tui/setup.go`:

```go
package tui

import (
	"context"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// ListFunc loads model ids for the token the user currently holds.
type ListFunc func(context.Context, string) ([]string, error)

// SetupInput is the resolved token and model plus the two side effects the cards need.
type SetupInput struct {
	Ctx        context.Context
	Key        string
	Model      string
	KeyFromEnv bool
	List       ListFunc
	SaveKey    func(string) error
	SaveModel  func(string) error
}

type setupPhase int

const (
	phaseToken setupPhase = iota
	phaseLoading
	phaseModels
	phaseError
	phaseDone
)

// SetupModel is the token card, then the model card, before the review deck.
type SetupModel struct {
	in         SetupInput
	phase      setupPhase
	key        string
	model      string
	draft      string
	ids        []string
	cursor     int
	err        string
	keyFromEnv bool
}

type setupListed struct{ ids []string }
type setupFailed struct{ text string }

// NewSetup opens the token card, the model list, or a finished model when both values already exist.
func NewSetup(in SetupInput) SetupModel {
	m := SetupModel{in: in, key: in.Key, model: in.Model, keyFromEnv: in.KeyFromEnv}
	switch {
	case in.Key != "" && in.Model != "":
		m.phase = phaseDone
	case in.Key == "":
		m.phase = phaseToken
	default:
		m.phase = phaseLoading
	}
	return m
}

func (m SetupModel) Key() string          { return m.key }
func (m SetupModel) ChosenModel() string  { return m.model }
func (m SetupModel) Done() bool           { return m.phase == phaseDone }

func (m SetupModel) Init() tea.Cmd {
	if m.phase == phaseLoading {
		return m.fetch()
	}
	return nil
}

func (m SetupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case setupListed:
		if len(msg.ids) == 0 {
			m.phase = phaseError
			m.err = "models: empty"
			return m, nil
		}
		m.ids = msg.ids
		m.cursor = 0
		m.draft = ""
		m.phase = phaseModels
		return m, nil
	case setupFailed:
		m.phase = phaseError
		m.err = msg.text
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	default:
		return m, nil
	}
}

func (m SetupModel) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.phase {
	case phaseToken:
		return m.onToken(k)
	case phaseLoading:
		if k.Code == tea.KeyEsc {
			m.phase = phaseDone
		}
		return m, nil
	case phaseModels:
		return m.onModels(k)
	case phaseError:
		return m.onError(k)
	default:
		return m, nil
	}
}

func (m SetupModel) onToken(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case k.Code == tea.KeyEnter:
		if m.draft == "" {
			m.phase = phaseDone
			return m, nil
		}
		if m.in.SaveKey == nil {
			m.phase = phaseError
			m.err = "save key"
			return m, nil
		}
		if err := m.in.SaveKey(m.draft); err != nil {
			m.phase = phaseError
			m.err = err.Error()
			return m, nil
		}
		m.key = m.draft
		m.draft = ""
		m.phase = phaseLoading
		return m, m.fetch()
	case k.Code == tea.KeyEsc:
		m.phase = phaseDone
		return m, nil
	case k.Code == tea.KeyBackspace:
		m.draft = dropLastRune(m.draft)
		return m, nil
	default:
		m.draft = appendPrintable(m.draft, k)
		return m, nil
	}
}

func (m SetupModel) onModels(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	shown := filterIDs(m.ids, m.draft)
	switch {
	case k.Code == tea.KeyUp:
		if m.cursor > 0 {
			m.cursor--
		}
	case k.Code == tea.KeyDown:
		if m.cursor+1 < len(shown) {
			m.cursor++
		}
	case k.Code == tea.KeyEnter:
		if m.cursor < 0 || m.cursor >= len(shown) {
			return m, nil
		}
		id := shown[m.cursor]
		if m.in.SaveModel == nil {
			m.phase = phaseError
			m.err = "save model"
			return m, nil
		}
		if err := m.in.SaveModel(id); err != nil {
			m.phase = phaseError
			m.err = err.Error()
			return m, nil
		}
		m.model = id
		m.phase = phaseDone
	case k.Code == tea.KeyEsc:
		m.phase = phaseDone
	case k.Code == tea.KeyBackspace:
		m.draft = dropLastRune(m.draft)
		m.cursor = 0
	default:
		before := m.draft
		m.draft = appendPrintable(m.draft, k)
		if m.draft != before {
			m.cursor = 0
		}
	}
	return m, nil
}

func (m SetupModel) onError(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.Code {
	case tea.KeyEsc:
		m.phase = phaseDone
	case tea.KeyEnter:
		if m.keyFromEnv {
			return m, nil
		}
		m.draft = ""
		m.err = ""
		m.phase = phaseToken
	}
	return m, nil
}

func (m SetupModel) View() tea.View {
	switch m.phase {
	case phaseToken:
		return tea.NewView("Token\n" + strings.Repeat("*", utf8.RuneCountInString(m.draft)))
	case phaseLoading:
		return tea.NewView("Modele")
	case phaseModels:
		var b strings.Builder
		b.WriteString(m.draft)
		b.WriteByte('\n')
		for i, id := range filterIDs(m.ids, m.draft) {
			if i == m.cursor {
				b.WriteString("> ")
			}
			b.WriteString(id)
			b.WriteByte('\n')
		}
		return tea.NewView(b.String())
	case phaseError:
		text := m.err
		if m.keyFromEnv {
			text += "\nodrzucony został klucz ze środowiska"
		}
		return tea.NewView(text)
	default:
		return tea.NewView("")
	}
}

func (m SetupModel) fetch() tea.Cmd {
	list := m.in.List
	key := m.key
	ctx := m.in.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		if list == nil {
			return setupFailed{text: "models: list"}
		}
		ids, err := list(ctx, key)
		if err != nil {
			return setupFailed{text: err.Error()}
		}
		return setupListed{ids: ids}
	}
}

func filterIDs(ids []string, q string) []string {
	if q == "" {
		return ids
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.Contains(id, q) {
			out = append(out, id)
		}
	}
	return out
}

func dropLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

func appendPrintable(s string, k tea.KeyPressMsg) string {
	if k.Text == "" || k.Code < 32 || k.Code == 127 {
		return s
	}
	return s + k.Text
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/tui -count=1 -run TestSetup`

Expected: PASS. Then `go test ./internal/tui -count=1` and expect PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui/setup.go internal/tui/setup_test.go
git commit -m "$(cat <<'EOF'
Ask for a missing OpenRouter key and model before the deck.

EOF
)"
```

---

### Task 4: Wire tui and agent

**Files:**
- Modify: `cmd/changegraph/app.go` (`providerClient`, around the current function)
- Modify: `cmd/changegraph/review.go` (`runTUI`, `runAgent`, `runAuthorReview`)
- Modify: `cmd/changegraph/author_cgo.go` (`authorReview` signature and the env model read)
- Modify: `cmd/changegraph/author_nocgo.go` (the same signature)
- Modify: `cmd/changegraph/author_test.go` and `cmd/changegraph/deck_test.go` (call sites of `authorReview`)
- Test: `cmd/changegraph/openrouter_setup_test.go`

**Interfaces:**
- Consumes: `openrouter.Load`, `openrouter.Save`, `openrouter.Resolve`, `openrouter.ListModels`, `tui.NewSetup`, `tui.SetupModel.Key`, `tui.SetupModel.ChosenModel`
- Produces:
  - `func providerClientFrom(apiKey, model string) (analysis.ModelClient, string, int, error)`
  - `func reviewCredentials(ctx context.Context, dir string, prompt bool) (key, model string, err error)`
  - `func promptOpenRouter(ctx context.Context, dir, key, model string, keyFromEnv bool) (string, string, error)`
  - `authorReview(ctx, repo, stateDir, sessionID, base, head, model string, client analysis.ModelClient, maxTokens int)`
  - `runAuthorReview(ctx, repo, dir, sessionID, base, head, apiKey, modelName string)`

- [ ] **Step 1: Write the failing test**

Create `cmd/changegraph/openrouter_setup_test.go`:

```go
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jedrz/changegraph/internal/adapters/openrouter"
	"github.com/jedrz/changegraph/internal/analysis"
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
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./cmd/changegraph -count=1 -run 'TestReviewCredentials|TestProviderClientFrom|TestAgentCredentials'`

Expected: FAIL to compile, `reviewCredentials` and `providerClientFrom` are undefined.

- [ ] **Step 3: Write the minimal implementation**

In `cmd/changegraph/app.go`, replace `providerClient` with a wrapper and move the body into `providerClientFrom`. Keep the timeout, max-token, endpoint, and redirect behavior. The key and model arguments replace the two `os.Getenv` reads:

```go
func providerClient() (analysis.ModelClient, string, int, error) {
	return providerClientFrom(os.Getenv(envAPIKey), os.Getenv(envModel))
}

// providerClientFrom is the raw OpenRouter client, or offlineModel when the key or model is empty.
// It does not write openrouter.json and it does not wrap a budget gate.
func providerClientFrom(apiKey, model string) (analysis.ModelClient, string, int, error) {
	timeout, err := envDuration(envTimeout, 30*time.Second)
	if err != nil {
		return nil, "", 0, err
	}
	maxTokens, err := envInt(envMaxTokens, 256)
	if err != nil {
		return nil, "", 0, err
	}
	if maxTokens <= 0 {
		return nil, "", 0, errors.New("model max tokens must be positive")
	}
	if apiKey != "" && model != "" {
		httpClient := &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("redirect refused")
			},
			Transport: &http.Transport{Proxy: nil},
		}
		client, err := openrouter.New(openrouter.Config{
			APIKey:   apiKey,
			Model:    model,
			Endpoint: os.Getenv(envEndpoint),
		}, httpClient)
		if err != nil {
			return nil, "", 0, err
		}
		return client, model, maxTokens, nil
	}
	if model == "" {
		model = "unconfigured"
	}
	return offlineModel{}, model, maxTokens, nil
}
```

In `cmd/changegraph/author_cgo.go` and `cmd/changegraph/author_nocgo.go`, add `model string` after `head string`:

```go
func authorReview(ctx context.Context, repo, stateDir, sessionID, base, head, model string, client analysis.ModelClient, maxTokens int) (authorResult, error) {
```

Replace the `!cgo` stub with the same parameter list. It still returns `CGO_REQUIRED`:

```go
func authorReview(context.Context, string, string, string, string, string, string, analysis.ModelClient, int) (authorResult, error) {
	return authorResult{}, &cli.Error{
		Exit:            cli.ExitFailed,
		Code:            "CGO_REQUIRED",
		Description:     "the Java review needs a binary built with CGO",
		SuggestedAction: "rebuild changegraph with CGO_ENABLED=1 and a C compiler",
	}
}
```

In `author_cgo.go`, delete the block that reads `os.Getenv(envModel)`. At the start of the function body, after the existing argument use begins, keep an empty model on the unconfigured path:

```go
	if model == "" {
		model = "unconfigured"
	}
```

Leave the `Annotate` call using that `model` argument. Do not read `CHANGEGRAPH_OPENROUTER_MODEL` inside `authorReview`.

Update every `authorReview` call in `cmd/changegraph/author_test.go` and `cmd/changegraph/deck_test.go` from:

```go
authorReview(ctx, repo, state, string(sess.ID), "", "", offlineModel{}, walk.AnnotationTokens(256, false))
```

to:

```go
authorReview(ctx, repo, state, string(sess.ID), "", "", "unconfigured", offlineModel{}, walk.AnnotationTokens(256, false))
```

In `cmd/changegraph/review.go`, change `runAuthorReview` so the caller supplies the key and model, and pass that model through:

```go
func runAuthorReview(ctx context.Context, repo, dir, sessionID, base, head, apiKey, modelName string) (authorResult, error) {
	store, err := sqlite.Open(ctx, filepath.Join(dir, sessionsDBName))
	if err != nil {
		return authorResult{}, workerError(err)
	}
	defer store.Close()
	client, model, tokens, err := providerClientFrom(apiKey, modelName)
	if err != nil {
		return authorResult{}, workerError(err)
	}
	envSet := os.Getenv(envMaxTokens) != ""
	tokens = walk.AnnotationTokens(tokens, envSet)
	limit, err := envInt64(envLimit, 0)
	if err != nil {
		return authorResult{}, workerError(err)
	}
	gated := packetGate{inner: client, ledger: store, model: model, limit: limit, tokens: tokens}
	return authorReview(ctx, repo, dir, sessionID, base, head, model, gated, tokens)
}
```

Add the resolver and the prompt next to `runTUI`. `prompt` false is the agent path and must not construct a Bubble Tea program:

```go
func reviewCredentials(ctx context.Context, dir string, prompt bool) (string, string, error) {
	file, err := openrouter.Load(dir)
	if err != nil {
		return "", "", err
	}
	key, model, keyFromEnv, _ := openrouter.Resolve(os.Getenv(envAPIKey), os.Getenv(envModel), file)
	if !prompt || (key != "" && model != "") {
		return key, model, nil
	}
	return promptOpenRouter(ctx, dir, key, model, keyFromEnv)
}

func promptOpenRouter(ctx context.Context, dir, key, model string, keyFromEnv bool) (string, string, error) {
	timeout, err := envDuration(envTimeout, 30*time.Second)
	if err != nil {
		return "", "", err
	}
	endpoint := os.Getenv(envEndpoint)
	program := tea.NewProgram(tui.NewSetup(tui.SetupInput{
		Ctx:        ctx,
		Key:        key,
		Model:      model,
		KeyFromEnv: keyFromEnv,
		List: func(ctx context.Context, key string) ([]string, error) {
			httpClient := &http.Client{
				Timeout: timeout,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return errors.New("redirect refused")
				},
				Transport: &http.Transport{Proxy: nil},
			}
			return openrouter.ListModels(ctx, endpoint, key, httpClient)
		},
		SaveKey:   func(value string) error { return saveOpenRouterField(dir, value, "") },
		SaveModel: func(value string) error { return saveOpenRouterField(dir, "", value) },
	}))
	final, err := program.Run()
	if err != nil {
		return "", "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     err.Error(),
			SuggestedAction: "run tui in a terminal",
		}
	}
	done, ok := final.(tui.SetupModel)
	if !ok {
		return "", "", &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "TUI",
			Description:     "setup screen returned the wrong model",
			SuggestedAction: "run tui in a terminal",
		}
	}
	return done.Key(), done.ChosenModel(), nil
}

func saveOpenRouterField(dir, key, model string) error {
	file, err := openrouter.Load(dir)
	if err != nil {
		return err
	}
	if key != "" {
		file.APIKey = key
	}
	if model != "" {
		file.Model = model
	}
	return openrouter.Save(dir, file)
}
```

`saveOpenRouterField` writes only the argument that is non-empty. The card never calls it with both, and it never writes an env value because the env failure card does not call `SaveKey`.

In `runTUI`, replace the existing `runAuthorReview` call with:

```go
	apiKey, modelName, err := reviewCredentials(ctx, dir, true)
	if err != nil {
		return err
	}
	if _, err := runAuthorReview(ctx, repo, dir, sessionID, base, head, apiKey, modelName); err != nil {
		return err
	}
```

In `runAgent`, replace the existing `runAuthorReview` call with the lines below. Leave the existing `if err != nil { return err }` that follows it:

```go
	apiKey, modelName, err := reviewCredentials(ctx, dir, false)
	if err != nil {
		return err
	}
	result, err := runAuthorReview(ctx, repo, dir, sessionID, base, head, apiKey, modelName)
```

Add these imports to `review.go` (`time` and `tea` are already imported):

```go
"net/http"

"github.com/jedrz/changegraph/internal/adapters/openrouter"
```

`app.go` already imports `openrouter`. Do not change `diagnosticConfig`. A hang in `TestReviewCredentialsEnvSkipsTheFile` or `TestReviewCredentialsSecondRunKeepsTheSavedKey` means `tea.NewProgram` ran; both values were already resolved and the prompt must not start.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./cmd/changegraph -count=1 -run 'TestReviewCredentials|TestProviderClientFrom|TestAgentCredentials'`

Expected: PASS.

Run: `go test -tags cgo ./cmd/changegraph -count=1 -run 'TestAuthorReview|TestLoadDeck|TestReviewCredentials|TestProviderClientFrom|TestAgentCredentials'`

Expected: PASS. `TestAuthorReviewNoJava` still reports an annotation that starts with `unconfigured`.

Run: `go test ./internal/adapters/openrouter ./internal/tui ./internal/walk -count=1`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cmd/changegraph/app.go cmd/changegraph/review.go cmd/changegraph/author_cgo.go cmd/changegraph/author_nocgo.go cmd/changegraph/author_test.go cmd/changegraph/deck_test.go cmd/changegraph/openrouter_setup_test.go
git commit -m "$(cat <<'EOF'
Read the saved OpenRouter key and model from tui and agent.

EOF
)"
```

Do not `git add -A`. Leave every unrelated dirty path unstaged.

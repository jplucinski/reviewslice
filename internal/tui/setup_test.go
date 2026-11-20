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
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
	if !m.Done() || m.Key() != "" || called {
		t.Fatalf("empty enter done %v key %q called %v", m.Done(), m.Key(), called)
	}
	m = NewSetup(SetupInput{Key: "sk", SaveModel: save, List: func(context.Context, string) ([]string, error) {
		return []string{"m"}, nil
	}})
	msg := m.Init()()
	next, _ = m.Update(msg)
	m = next.(SetupModel)
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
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
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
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
		SaveKey:   func(v string) error { keys = append(keys, v); return nil },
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
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
	if !m.Done() || m.ChosenModel() != "" || m.Key() != "env-key" {
		t.Fatalf("esc %+v", m.Key())
	}
}

func TestSetupCtrlCDoesNotSaveAndQuits(t *testing.T) {
	var keySaved, modelSaved bool
	saveKey := func(string) error { keySaved = true; return nil }
	saveModel := func(string) error { modelSaved = true; return nil }
	m := NewSetup(SetupInput{SaveKey: saveKey, SaveModel: saveModel})
	m = typeSetup(t, m, "sk-draft")
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
	if !m.Done() || keySaved || modelSaved || m.Key() != "" {
		t.Fatalf("ctrl+c done %v keySaved %v modelSaved %v key %q", m.Done(), keySaved, modelSaved, m.Key())
	}
}

func TestSetupTokenEnterKeepsExistingModelWithoutList(t *testing.T) {
	var listCalls int
	m := NewSetup(SetupInput{
		Model:     "env-model",
		SaveKey:   func(string) error { return nil },
		SaveModel: func(string) error { t.Fatal("model was saved"); return nil },
		List: func(context.Context, string) ([]string, error) {
			listCalls++
			return nil, errors.New("list should not run")
		},
	})
	m = typeSetup(t, m, "sk-new")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
	if !m.Done() || m.ChosenModel() != "env-model" || listCalls != 0 {
		t.Fatalf("done %v model %q list %d", m.Done(), m.ChosenModel(), listCalls)
	}
}

func TestSetupLateListMsgDoesNotLeaveDone(t *testing.T) {
	m := NewSetup(SetupInput{Key: "sk", List: func(context.Context, string) ([]string, error) {
		return []string{"m"}, nil
	}})
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(SetupModel)
	assertQuitCmd(t, cmd)
	if !m.Done() {
		t.Fatal("expected done after esc on loading")
	}
	next, _ = m.Update(setupListed{ids: []string{"late"}})
	m = next.(SetupModel)
	if !m.Done() {
		t.Fatal("listed msg left done phase")
	}
	if m.ChosenModel() != "" {
		t.Fatalf("model changed %q", m.ChosenModel())
	}
	next, _ = m.Update(setupFailed{text: "too late"})
	m = next.(SetupModel)
	if !m.Done() {
		t.Fatal("failed msg left done phase")
	}
}

func assertQuitCmd(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("cmd %#v", cmd())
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

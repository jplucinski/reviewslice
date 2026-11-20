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
	_, err = ModelsURL("https://evil.example/api/v1/chat/completions")
	if err == nil || !strings.HasPrefix(err.Error(), "models:") {
		t.Fatalf("foreign host %v", err)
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

func TestListModelsPrefixesTransportErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	_, err := ListModels(context.Background(), srv.URL+"/api/v1/chat/completions", "sk", srv.Client())
	if err == nil || !strings.HasPrefix(err.Error(), "models:") || strings.Contains(err.Error(), "sk") {
		t.Fatalf("err %v", err)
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

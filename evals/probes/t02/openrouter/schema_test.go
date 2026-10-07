package openrouter_test

import (
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func chatCompletionsSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc := map[string]any{
		"$schema":  "https://json-schema.org/draft/2020-12/schema",
		"type":     "object",
		"required": []any{"model", "messages"},
		"properties": map[string]any{
			"model": map[string]any{"type": "string", "minLength": 1},
			"messages": map[string]any{
				"type":     "array",
				"minItems": 1,
				"items": map[string]any{
					"type":     "object",
					"required": []any{"role", "content"},
					"properties": map[string]any{
						"role":    map[string]any{"enum": []any{"system", "user", "assistant"}},
						"content": map[string]any{"type": "string"},
					},
					"additionalProperties": false,
				},
			},
			"response_format": map[string]any{
				"type":     "object",
				"required": []any{"type", "json_schema"},
				"properties": map[string]any{
					"type": map[string]any{"const": "json_schema"},
					"json_schema": map[string]any{
						"type":     "object",
						"required": []any{"name", "schema"},
						"properties": map[string]any{
							"name":   map[string]any{"type": "string", "minLength": 1},
							"schema": map[string]any{"type": "object"},
						},
						"additionalProperties": false,
					},
				},
				"additionalProperties": false,
			},
		},
		"additionalProperties": false,
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("openrouter-chat.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("openrouter-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func TestOpenRouterChatBodySchema(t *testing.T) {
	sch := chatCompletionsSchema(t)
	body := map[string]any{
		"model": "openai/gpt-4o-mini",
		"messages": []any{
			map[string]any{"role": "user", "content": "ping"},
		},
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "probe",
				"schema": map[string]any{"type": "object"},
			},
		},
	}
	if err := sch.Validate(body); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRouterChatBodyRejectsMissingModel(t *testing.T) {
	sch := chatCompletionsSchema(t)
	body := map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": "ping"},
		},
	}
	if err := sch.Validate(body); err == nil {
		t.Fatal("expected schema rejection without model")
	}
}

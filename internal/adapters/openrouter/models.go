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
		return "", fmt.Errorf("models: %w", err)
	}
	u, err := url.Parse(chatEndpoint)
	if err != nil {
		return "", fmt.Errorf("models: %w", err)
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
		return nil, fmt.Errorf("models: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("models: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("models: %w", err)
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

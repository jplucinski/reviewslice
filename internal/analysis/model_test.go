package analysis

import (
	"context"
	"testing"
)

type fakeClient struct{}

func (fakeClient) Analyze(ctx context.Context, req Request) (Response, error) {
	return Response{}, nil
}

func TestModelClientFakeIsTestOnly(t *testing.T) {
	var client ModelClient = fakeClient{}
	if _, err := client.Analyze(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
	var cost Cost
	if cost.Known || cost.Amount != "" {
		t.Fatalf("unknown cost = %+v", cost)
	}
}

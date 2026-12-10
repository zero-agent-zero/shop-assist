package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReasoningEffortFromContext(t *testing.T) {
	var got []map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]json.RawMessage
		json.Unmarshal(raw, &body)
		got = append(got, body)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	msgs := []Message{{Role: "user", Content: "hi"}}
	if _, err := c.Chat(WithReasoningEffort(context.Background(), "low"), msgs); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chat(context.Background(), msgs); err != nil {
		t.Fatal(err)
	}
	if string(got[0]["reasoning_effort"]) != `"low"` {
		t.Errorf("with effort: %s", got[0]["reasoning_effort"])
	}
	if _, ok := got[1]["reasoning_effort"]; ok {
		t.Errorf("without effort the field is sent")
	}
}

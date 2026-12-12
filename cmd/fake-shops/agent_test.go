package main

import (
	"encoding/json"
	"testing"
)

func TestFakeAgentWaitsForGoChecksAndUsesSearchResult(t *testing.T) {
	f := &fixtures{products: map[int64][]byte{40000921: []byte(`{"data":{"product":{"title_fa":"مادربرد ام اس آی مدل PRO B760M-A"}}}`)}}
	f.resetStats()
	var req chatRequest
	if err := json.Unmarshal([]byte(`{"messages":[
		{"role":"system","content":"Step: build"},
		{"role":"user","content":"{\"visitorNote\":\"agent-repair-fixture\",\"categories\":{\"motherboard\":{\"candidates\":[{\"id\":\"p:7\",\"title\":\"مادربرد ام اس آی مدل PRO B760M-A\"}]},\"cpu\":{\"candidates\":[{\"id\":\"d:40000031\"}]}}}"}
	]}`), &req); err != nil {
		t.Fatal(err)
	}
	msg, ok := f.reply(req)
	body, _ := json.Marshal(msg)
	var response struct {
		ToolCalls []struct {
			ID       string `json:"id"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tool_calls"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	if !ok || len(response.ToolCalls) != 1 || response.ToolCalls[0].Function.Name != "check_build" {
		t.Fatalf("first reply = %s", body)
	}
}

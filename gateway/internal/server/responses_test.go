package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/codearts"
	"codearts2api/internal/protocol"
	"codearts2api/internal/registry"
	"codearts2api/internal/store"
)

func TestCodexResponsesToolConversionAndCustomUnwrap(t *testing.T) {
	body := map[string]any{
		"tools": []any{
			map[string]any{
				"type":        "function",
				"name":        "exec_command",
				"description": "Run a shell command",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"cmd": map[string]any{"type": "string"}}},
			},
			map[string]any{
				"type":        "custom",
				"name":        "apply_patch",
				"description": "Apply a freeform patch",
				"format":      map[string]any{"type": "grammar", "syntax": "lark"},
			},
			map[string]any{
				"type": "local_shell",
			},
			map[string]any{
				"type": "shell",
			},
			map[string]any{
				"type": "web_search",
			},
		},
	}

	tools, kinds := convertResponsesTools(body)
	if len(tools) != 4 {
		t.Fatalf("expected 4 converted tools (excluding web_search), got %d", len(tools))
	}
	if kinds["exec_command"] != "function" {
		t.Errorf("exec_command kind = %q, want function", kinds["exec_command"])
	}
	if kinds["apply_patch"] != "custom" {
		t.Errorf("apply_patch kind = %q, want custom", kinds["apply_patch"])
	}
	if kinds["local_shell"] != "local_shell" {
		t.Errorf("local_shell kind = %q, want local_shell", kinds["local_shell"])
	}
	if kinds["shell"] != "shell" {
		t.Errorf("shell kind = %q, want shell", kinds["shell"])
	}

	// Custom tool call unwrapping
	patchText := "*** Begin Patch\n*** Add File: make_ppt.py\n+print('ok')\n*** End Patch"
	wrappedArgs, _ := json.Marshal(map[string]string{"input": patchText})
	item := buildResponsesToolItem(responsesToolCall{
		id:   "call_patch_1",
		name: "apply_patch",
		args: string(wrappedArgs),
	}, kinds)
	if item["type"] != "custom_tool_call" {
		t.Fatalf("expected custom_tool_call, got %v", item["type"])
	}
	if item["input"] != patchText {
		t.Errorf("unwrapped input = %q, want %q", item["input"], patchText)
	}

	// Local shell call mapping
	lsItem := buildResponsesToolItem(responsesToolCall{
		id:   "call_ls_1",
		name: "local_shell",
		args: `{"command":["python","make_ppt.py"],"working_directory":"C:/work"}`,
	}, kinds)
	if lsItem["type"] != "local_shell_call" {
		t.Fatalf("expected local_shell_call, got %v", lsItem["type"])
	}
	action, ok := lsItem["action"].(map[string]any)
	if !ok || action["type"] != "exec" {
		t.Fatalf("unexpected local_shell action: %#v", lsItem["action"])
	}

	// Function tool with empty arguments normalizes to "{}"
	fnItem := buildResponsesToolItem(responsesToolCall{
		id:   "",
		name: "exec_command",
		args: "",
	}, kinds)
	if fnItem["type"] != "function_call" || fnItem["arguments"] != "{}" {
		t.Fatalf("unexpected normalized function_call: %#v", fnItem)
	}
	if strAny(fnItem["call_id"]) == "" {
		t.Errorf("expected generated non-empty call_id")
	}
}

func TestCodexResponsesInputHistoryAndArrayToolOutput(t *testing.T) {
	body := map[string]any{
		"instructions": "You are Codex.",
		"input": []any{
			map[string]any{
				"type":    "message",
				"role":    "developer",
				"content": []any{map[string]any{"type": "input_text", "text": "Workspace policy."}},
			},
			map[string]any{
				"type":    "message",
				"role":    "user",
				"content": []any{map[string]any{"type": "input_text", "text": "帮我生成一份 PPT"}},
			},
			map[string]any{
				"type":    "custom_tool_call",
				"call_id": "call_1",
				"name":    "apply_patch",
				"input":   "*** Begin Patch\n*** End Patch",
			},
			map[string]any{
				"type":    "custom_tool_call_output",
				"call_id": "call_1",
				"output":  []any{map[string]any{"type": "input_text", "text": "Success. Created make_ppt.py"}},
			},
			map[string]any{
				"type":    "message",
				"role":    "developer",
				"content": []any{map[string]any{"type": "input_text", "text": "Skill update mid-chat"}},
			},
			map[string]any{
				"type":      "function_call",
				"call_id":   "call_2",
				"name":      "exec_command",
				"arguments": `{"cmd":"python make_ppt.py"}`,
			},
			map[string]any{
				"type":    "function_call_output",
				"call_id": "call_2",
				"output":  []any{map[string]any{"type": "input_text", "text": "Saved deck.pptx"}},
			},
		},
	}

	msgs := protocol.SanitizeOpenAIMessages(convertResponsesInputToMessages(body))
	if len(msgs) != 7 {
		t.Fatalf("expected 7 messages, got %d: %#v", len(msgs), msgs)
	}
	// Leading instructions + leading developer merged into single system message
	if msgs[0]["role"] != "system" || !strings.Contains(strAny(msgs[0]["content"]), "Workspace policy.") {
		t.Errorf("expected merged leading system message, got %#v", msgs[0])
	}
	// custom_tool_call -> assistant with tool_calls
	if msgs[2]["role"] != "assistant" {
		t.Errorf("expected assistant tool_calls at index 2, got %#v", msgs[2])
	}
	// custom_tool_call_output with array output -> non-empty role=tool
	if msgs[3]["role"] != "tool" || msgs[3]["tool_call_id"] != "call_1" || msgs[3]["content"] != "Success. Created make_ppt.py" {
		t.Errorf("unexpected custom_tool_call_output at index 3: %#v", msgs[3])
	}
	// Mid-conversation developer -> user message (never mid-stream system)
	if msgs[4]["role"] != "user" || !strings.Contains(strAny(msgs[4]["content"]), "Skill update mid-chat") {
		t.Errorf("expected mid-conversation developer converted to user at index 4, got %#v", msgs[4])
	}
	// function_call_output array extracted cleanly
	if msgs[6]["role"] != "tool" || msgs[6]["content"] != "Saved deck.pptx" {
		t.Errorf("unexpected function_call_output at index 6: %#v", msgs[6])
	}
}

func TestCodexResponsesStreamingWithFunctionAndCustomTool(t *testing.T) {
	s := newTestServer(t, 1, 1)
	s.Cred = codearts.NewManager(s.Up)
	s.Reg.Replace([]registry.Model{{ID: "glm-5.3"}})
	s.Store.UpdateSettings(func(st *store.Settings) {
		st.AllowCreditModels = true
	})
	s.Store.SetAccountSession("a", &codearts.Session{
		AccessKey:     "ak-a",
		SecretKey:     "sk-a",
		SecurityToken: "st-a",
		ExpiresAt:     time.Now().Add(time.Hour),
	})
	s.Up.HTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var captured map[string]any
			raw, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(raw, &captured)
			if stream, _ := captured["stream"].(bool); !stream {
				t.Errorf("expected upstream stream=true for streaming /v1/responses")
			}
			tools, _ := captured["tools"].([]any)
			if len(tools) != 2 {
				t.Errorf("expected 2 forwarded tools (exec_command + apply_patch), got %d", len(tools))
			}

			sse := strings.Join([]string{
				`data: {"id":"chatcmpl-1","model":"glm-5.3","choices":[{"index":0,"delta":{"reasoning_content":"Plan PPT"}}]}`,
				`data: {"id":"chatcmpl-1","model":"glm-5.3","choices":[{"index":0,"delta":{"content":"好的，我来先创建脚本。"}}]}`,
				`data: {"id":"chatcmpl-1","model":"glm-5.3","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_patch","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"*** Begin Patch\\n"}}]}}]}`,
				`data: {"id":"chatcmpl-1","model":"glm-5.3","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"*** End Patch\"}"}}]}}]}`,
				`data: {"id":"chatcmpl-1","model":"glm-5.3","choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_exec","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"python make_ppt.py\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":42,"total_tokens":142}}`,
				`data: [DONE]`,
			}, "\n\n") + "\n\n"

			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sse)),
			}, nil
		}),
	}

	reqBody := map[string]any{
		"model":        "glm-5.3",
		"stream":       true,
		"instructions": "You are Codex.",
		"input":        "帮我生成一份 PPT",
		"tools": []any{
			map[string]any{
				"type":        "function",
				"name":        "exec_command",
				"description": "Run command",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"cmd": map[string]any{"type": "string"}}},
			},
			map[string]any{
				"type":        "custom",
				"name":        "apply_patch",
				"description": "Apply patch",
			},
		},
	}
	b, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(b))
	rec := httptest.NewRecorder()

	s.handleCodexResponses(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	for _, want := range []string{
		"event: response.created",
		"event: response.in_progress",
		"event: response.reasoning_summary_text.delta",
		"event: response.output_text.delta",
		"event: response.custom_tool_call_input.done",
		`"type":"custom_tool_call"`,
		`"input":"*** Begin Patch\n*** End Patch"`,
		"event: response.function_call_arguments.done",
		`"type":"function_call"`,
		`"name":"exec_command"`,
		"event: response.completed",
	} {
		if !strings.Contains(bodyStr, want) {
			t.Errorf("SSE output missing %q\nfull body:\n%s", want, bodyStr)
		}
	}
}

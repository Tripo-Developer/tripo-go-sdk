package tripo3d

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"
)

const chatReply = `{"id":"c1","created":7,"model":"m","choices":[{"index":0,"finish_reason":"stop",
	"message":{"role":"assistant","content":"Hi","reasoning_content":"think"}}],
	"usage":{"prompt_tokens":9,"completion_tokens":2,"total_tokens":11,
	"prompt_tokens_details":{"cached_tokens":4},"completion_tokens_details":{"reasoning_tokens":1}}}`

func chatParams() ChatCompletionParams {
	return ChatCompletionParams{Model: "m", Messages: []ChatMessage{{Role: ChatRoleUser, Content: "hi"}}}
}

func TestCreateChatCompletion(t *testing.T) {
	var body map[string]interface{}
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openai/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		body = readJSONBody(t, r)
		w.Header().Set("X-Tripo-Task-Id", "t1")
		_, _ = io.WriteString(w, chatReply)
	})
	reply, err := client.CreateChatCompletion(context.Background(), ChatCompletionParams{
		Model: "m",
		Messages: []ChatMessage{
			{Role: ChatRoleUser, Parts: []ChatContentPart{ChatText("see"), ChatImage("https://x/a.png"), ChatFile("a.pdf", "data:application/pdf;base64,AA==")}},
			{Role: ChatRoleAssistant, ReasoningContent: "why", ToolCalls: []ChatToolCall{{ID: "k", Type: "function", Function: ChatFunctionCall{Name: "f", Arguments: "{}"}}}},
			{Role: ChatRoleTool, ToolCallID: "k", Content: "42"},
		},
		MaxCompletionTokens: Int64(64),
		Tools:               []ChatTool{{Name: "f", Parameters: json.RawMessage(`{"type":"object"}`)}},
		ToolChoice:          "auto",
		Extra:               map[string]interface{}{"stream": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := jsonValue(t, `{"model":"m","max_completion_tokens":64,"tool_choice":"auto",
		"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}],
		"messages":[
			{"role":"user","content":[{"type":"text","text":"see"},{"type":"image_url","image_url":{"url":"https://x/a.png"}},
				{"type":"file","file":{"filename":"a.pdf","file_data":"data:application/pdf;base64,AA=="}}]},
			{"role":"assistant","content":null,"reasoning_content":"why","tool_calls":[{"id":"k","type":"function","function":{"name":"f","arguments":"{}"}}]},
			{"role":"tool","content":"42","tool_call_id":"k"}]}`)
	if !reflect.DeepEqual(interface{}(body), want) {
		t.Errorf("body = %v", body)
	}
	if reply.Text() != "Hi" || reply.TaskID != "t1" || reply.Choices[0].Message.ReasoningContent != "think" ||
		reply.Usage.PromptTokensDetails.CachedTokens != 4 || reply.Usage.CompletionTokensDetails.ReasoningTokens != 1 {
		t.Errorf("reply = %+v", reply)
	}
}

func TestStreamChatCompletionAssemblesTheReply(t *testing.T) {
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body := readJSONBody(t, r)
		if body["stream"] != true || !reflect.DeepEqual(body["stream_options"], map[string]interface{}{"include_usage": true}) {
			t.Errorf("body = %v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream;charset=UTF-8")
		w.Header().Set("X-Tripo-Task-Id", "t1")
		// Like the real server: a comment, a doubled blank line, and no blank
		// line after [DONE].
		_, _ = io.WriteString(w, `: keep-alive

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"th"}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"reasoning_content":"ink","content":"H"}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"content":"i"}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"f","arguments":""}}]}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"n\":"}}]}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}},{"index":1,"id":"b","function":{"name":"g","arguments":"{}"}}]}}]}

data: {"id":"c1","created":7,"model":"m","choices":[{"index":0,"finish_reason":"tool_calls","delta":{}}]}


data: {"id":"c1","created":7,"model":"m","choices":[],"usage":{"prompt_tokens":9,"completion_tokens":2,"total_tokens":11}}

data: [DONE]
`)
	})
	var text string
	var chunks int
	reply, err := client.StreamChatCompletion(context.Background(), chatParams(), func(c *ChatChunk) {
		text += c.Text()
		chunks++
	})
	if err != nil {
		t.Fatal(err)
	}
	if text != "Hi" || chunks != 8 {
		t.Errorf("text = %q, chunks = %d", text, chunks)
	}
	want := ChatMessage{Role: "assistant", Content: "Hi", ReasoningContent: "think", ToolCalls: []ChatToolCall{
		{ID: "a", Type: "function", Function: ChatFunctionCall{Name: "f", Arguments: `{"n":1}`}},
		{ID: "b", Type: "function", Function: ChatFunctionCall{Name: "g", Arguments: "{}"}},
	}}
	if !reflect.DeepEqual(reply.Choices[0].Message, want) || reply.Choices[0].FinishReason != ChatFinishToolCalls {
		t.Errorf("choice = %+v", reply.Choices[0])
	}
	if reply.ID != "c1" || reply.TaskID != "t1" || reply.Usage.TotalTokens != 11 {
		t.Errorf("reply = %+v", reply)
	}
}

func TestStreamChatCompletionFailures(t *testing.T) {
	stream := func(events string) error {
		_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, events)
		})
		_, err := client.StreamChatCompletion(context.Background(), chatParams(), nil)
		return err
	}
	var chatErr *ChatError
	if err := stream("data: {\"error\":{\"message\":\"boom\",\"code\":\"upstream_error\"}}\n\n"); !errors.As(err, &chatErr) || chatErr.Code != ChatErrorUpstream || chatErr.StatusCode != 200 {
		t.Errorf("error event: %v", err)
	}
	var reqErr *RequestError
	if err := stream("data: {\"id\":\"c\",\"choices\":[]}\n\n"); !errors.As(err, &reqErr) || !reqErr.Indeterminate {
		t.Errorf("truncated stream: %v", err)
	}
}

func TestChatErrorsAndRetries(t *testing.T) {
	for _, tc := range []struct {
		status    int
		body      string
		code      string
		wantCalls int
	}{
		{429, `{"error":{"code":"rate_limit_exceeded","message":"slow"}}`, ChatErrorRateLimit, 2},
		{429, `{"error":{"code":"insufficient_quota","message":"empty"}}`, ChatErrorInsufficientQuota, 1},
		{502, `{"error":{"code":"upstream_error","message":"bad"}}`, ChatErrorUpstream, 1},
		{400, `{"error":{"type":"invalid_request_error","param":"metadata","message":"unsupported parameter"}}`, "", 1},
	} {
		calls := 0
		_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Retry-After", "0")
			w.Header().Set("X-Request-Id", "r1")
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		})
		_, err := client.CreateChatCompletion(context.Background(), chatParams())
		var chatErr *ChatError
		if !errors.As(err, &chatErr) || chatErr.Code != tc.code || chatErr.StatusCode != tc.status || chatErr.RequestID != "r1" {
			t.Errorf("%s: err = %v", tc.body, err)
		}
		if calls != tc.wantCalls {
			t.Errorf("%s: calls = %d, want %d", tc.body, calls, tc.wantCalls)
		}
	}

	// A bare 502 from a proxy says nothing about billing.
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) })
	_, err := client.CreateChatCompletion(context.Background(), chatParams())
	var reqErr *RequestError
	if !errors.As(err, &reqErr) || !reqErr.Indeterminate {
		t.Errorf("bare 502: %v", err)
	}
	// Errors raised before the chat handler use the regular envelope.
	_, client = newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, map[string]interface{}{"code": 4001, "message": "No endpoint found"})
	})
	_, err = client.ListChatModels(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 4001 {
		t.Errorf("envelope error: %v", err)
	}
}

func TestListChatModelsAndValidation(t *testing.T) {
	calls := 0
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4.1-mini","object":"model","created":1,"owned_by":"openai"}]}`)
	})
	models, err := client.ListChatModels(context.Background())
	if err != nil || !reflect.DeepEqual(models, []ChatModel{{ID: "gpt-4.1-mini", Created: 1, OwnedBy: "openai"}}) {
		t.Errorf("models = %v, %v", models, err)
	}
	noModel, noMessages := chatParams(), chatParams()
	noModel.Model, noMessages.Messages = "", nil
	for _, p := range []ChatCompletionParams{noModel, noMessages} {
		if _, err := client.CreateChatCompletion(context.Background(), p); err == nil {
			t.Error("expected an error")
		}
		if _, err := client.StreamChatCompletion(context.Background(), p, nil); err == nil {
			t.Error("expected an error")
		}
	}
	if calls != 1 {
		t.Errorf("calls = %d", calls)
	}
}

func TestChatOutlastsAShortClientTimeout(t *testing.T) {
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = io.WriteString(w, chatReply)
	})
	client.timeout = 10 * time.Millisecond
	if _, err := client.CreateChatCompletion(context.Background(), chatParams()); err != nil {
		t.Error(err)
	}
}

package tripo3d

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The server ends a plain chat request after 60 seconds and a streamed one
// after 300. A shorter ClientOptions.Timeout is raised past that, so that the
// server's own answer arrives.
const (
	chatTimeout       = 90 * time.Second
	chatStreamTimeout = 330 * time.Second
)

// ChatError.Code values.
const (
	ChatErrorModelNotFound = "model_not_found"
	// ChatErrorInsufficientQuota means the balance does not cover the credits
	// reserved for the request. Lowering MaxCompletionTokens reserves less.
	ChatErrorInsufficientQuota = "insufficient_quota"
	ChatErrorRateLimit         = "rate_limit_exceeded"
	ChatErrorContentPolicy     = "content_policy_violation"
	// ChatErrorUpstream and ChatErrorUpstreamTimeout are failures of the
	// model provider. The request is refunded in full.
	ChatErrorUpstream        = "upstream_error"
	ChatErrorUpstreamTimeout = "upstream_timeout"
)

// ChatMessage.Role values.
const (
	ChatRoleSystem    = "system"
	ChatRoleUser      = "user"
	ChatRoleAssistant = "assistant"
	// ChatRoleTool answers one of the assistant's ToolCalls.
	ChatRoleTool = "tool"
)

// ChatChoice.FinishReason values.
const (
	ChatFinishStop = "stop"
	// ChatFinishLength means MaxCompletionTokens was reached. Reasoning
	// tokens count too, so the reply may even be empty.
	ChatFinishLength        = "length"
	ChatFinishToolCalls     = "tool_calls"
	ChatFinishContentFilter = "content_filter"
)

// ChatMessage is one message of a conversation. To continue a conversation,
// append the assistant's message from the response as it is.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Parts replaces Content in a message with images or files, which only
	// user messages may carry.
	Parts []ChatContentPart `json:"-"`
	// ReasoningContent is the reasoning some models return next to the reply.
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []ChatToolCall `json:"tool_calls,omitempty"`
	// ToolCallID is the ID of the call that a ChatRoleTool message answers.
	ToolCallID string `json:"tool_call_id,omitempty"`
}

// MarshalJSON implements json.Marshaler.
func (m ChatMessage) MarshalJSON() ([]byte, error) {
	type plain ChatMessage
	out := struct {
		plain
		Content interface{} `json:"content"`
	}{plain(m), m.Content}
	if len(m.Parts) > 0 {
		out.Content = m.Parts
	} else if m.Content == "" && len(m.ToolCalls) > 0 {
		out.Content = nil
	}
	return json.Marshal(out)
}

// ChatContentPart is a piece of a message. Build one with ChatText, ChatImage
// or ChatFile.
type ChatContentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *ChatImageURL `json:"image_url,omitempty"`
	File     *ChatFileData `json:"file,omitempty"`
}

// ChatImageURL is the image of a ChatContentPart.
type ChatImageURL struct {
	URL string `json:"url"`
	// Detail is "auto", "low" or "high".
	Detail string `json:"detail,omitempty"`
}

// ChatFileData is the file of a ChatContentPart.
type ChatFileData struct {
	Filename string `json:"filename,omitempty"`
	FileData string `json:"file_data"`
}

// ChatText is a text part.
func ChatText(text string) ChatContentPart {
	return ChatContentPart{Type: "text", Text: text}
}

// ChatImage is an image part. url is a public URL that the model provider can
// download, or a data:image/...;base64, URI. A file_token does not work here.
func ChatImage(url string) ChatContentPart {
	return ChatContentPart{Type: "image_url", ImageURL: &ChatImageURL{URL: url}}
}

// ChatFile is a file part, such as a PDF. dataURI has the form
// data:application/pdf;base64,... Not every model reads files.
func ChatFile(filename, dataURI string) ChatContentPart {
	return ChatContentPart{Type: "file", File: &ChatFileData{Filename: filename, FileData: dataURI}}
}

// ChatTool is a function the model may call.
type ChatTool struct {
	Name        string
	Description string
	// Parameters is a JSON Schema: a map, a struct or a json.RawMessage.
	Parameters interface{}
}

// MarshalJSON implements json.Marshaler.
func (t ChatTool) MarshalJSON() ([]byte, error) {
	function := map[string]interface{}{"name": t.Name}
	if t.Description != "" {
		function["description"] = t.Description
	}
	if t.Parameters != nil {
		function["parameters"] = t.Parameters
	}
	return json.Marshal(map[string]interface{}{"type": "function", "function": function})
}

// ChatToolCall is a function call requested by the model.
type ChatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ChatFunctionCall `json:"function"`
}

// ChatFunctionCall is the function of a ChatToolCall.
type ChatFunctionCall struct {
	Name string `json:"name"`
	// Arguments is JSON text written by the model; it may be invalid.
	Arguments string `json:"arguments"`
}

// ChatCompletionParams are the parameters for
// POST /v3/openai/chat/completions. The server rejects fields it does not
// know, including Metadata and ExternalTaskID.
type ChatCompletionParams struct {
	// Model is an ID from Client.ListChatModels.
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`

	// MaxCompletionTokens limits the output, reasoning included. The server
	// defaults to 4096 and reserves the credits for all of it up front.
	MaxCompletionTokens *int64 `json:"max_completion_tokens,omitempty"`
	// ReasoningEffort, such as "low", "medium" or "high", only affects
	// reasoning models.
	ReasoningEffort *string `json:"reasoning_effort,omitempty"`

	Tools []ChatTool `json:"tools,omitempty"`
	// ToolChoice is "auto", "none", "required" or an object naming a function.
	ToolChoice interface{} `json:"tool_choice,omitempty"`
	// ResponseFormat requests JSON output, for example
	// map[string]string{"type": "json_object"}.
	ResponseFormat interface{} `json:"response_format,omitempty"`

	Temperature      *float64           `json:"temperature,omitempty"`
	TopP             *float64           `json:"top_p,omitempty"`
	PresencePenalty  *float64           `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64           `json:"frequency_penalty,omitempty"`
	Stop             []string           `json:"stop,omitempty"`
	Seed             *int64             `json:"seed,omitempty"`
	LogitBias        map[string]float64 `json:"logit_bias,omitempty"`
	User             *string            `json:"user,omitempty"`

	Extra map[string]interface{} `json:"-"`
}

// ChatCompletion is a model's reply.
type ChatCompletion struct {
	// ID is assigned by the model provider. TaskID is the Tripo3D task, which
	// GetTask and the usage records know.
	ID      string       `json:"id"`
	TaskID  string       `json:"-"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []ChatChoice `json:"choices"`
	Usage   *ChatUsage   `json:"usage"`
}

// Text returns the text of the reply, or "" if there is none.
func (c *ChatCompletion) Text() string {
	if c == nil || len(c.Choices) == 0 {
		return ""
	}
	return c.Choices[0].Message.Content
}

// ChatChoice is the reply inside a ChatCompletion. There is always one.
type ChatChoice struct {
	Index   int         `json:"index"`
	Message ChatMessage `json:"message"`
	// FinishReason is one of the ChatFinish constants.
	FinishReason string `json:"finish_reason"`
}

// ChatUsage counts the tokens that are billed.
type ChatUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	TotalTokens         int64 `json:"total_tokens"`
	PromptTokensDetails struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// ChatChunk is one event of a streamed reply.
type ChatChunk struct {
	ID      string            `json:"id"`
	Created int64             `json:"created"`
	Model   string            `json:"model"`
	Choices []ChatChunkChoice `json:"choices"`
	// Usage is set on the last chunk only, which has no Choices.
	Usage *ChatUsage `json:"usage"`
}

// Text returns the text this chunk adds to the reply, which may be "".
func (c *ChatChunk) Text() string {
	if c == nil || len(c.Choices) == 0 {
		return ""
	}
	return c.Choices[0].Delta.Content
}

// ChatChunkChoice is the choice inside a ChatChunk.
type ChatChunkChoice struct {
	Index        int       `json:"index"`
	Delta        ChatDelta `json:"delta"`
	FinishReason string    `json:"finish_reason"`
}

// ChatDelta is what a chunk adds to the message.
type ChatDelta struct {
	Role             string              `json:"role"`
	Content          string              `json:"content"`
	ReasoningContent string              `json:"reasoning_content"`
	ToolCalls        []ChatToolCallDelta `json:"tool_calls"`
}

// ChatToolCallDelta is a fragment of the tool call at Index.
type ChatToolCallDelta struct {
	Index int `json:"index"`
	ChatToolCall
}

// ChatModel is one entry of Client.ListChatModels.
type ChatModel struct {
	ID      string `json:"id"`
	Created int64  `json:"created"`
	// OwnedBy is the vendor, such as "openai" or "anthropic".
	OwnedBy string `json:"owned_by"`
}

// ListChatModels calls GET /v3/openai/models and returns the models that
// CreateChatCompletion accepts.
func (c *Client) ListChatModels(ctx context.Context) ([]ChatModel, error) {
	var list struct {
		Data []ChatModel `json:"data"`
	}
	if err := c.doOpenAI(ctx, http.MethodGet, "/openai/models", nil, &list, requestOptions{}); err != nil {
		return nil, err
	}
	return list.Data, nil
}

// CreateChatCompletion calls POST /v3/openai/chat/completions and returns the
// whole reply at once. The server gives up after 60 seconds; use
// StreamChatCompletion for long replies.
//
// It is billed by tokens. Failures are returned as *ChatError.
func (c *Client) CreateChatCompletion(ctx context.Context, params ChatCompletionParams) (*ChatCompletion, error) {
	body, err := chatPayload("CreateChatCompletion", params)
	if err != nil {
		return nil, err
	}
	delete(body, "stream")
	delete(body, "stream_options")
	var completion ChatCompletion
	opts := requestOptions{
		timeout:  maxDuration(c.timeout, chatTimeout),
		onHeader: func(h http.Header) { completion.TaskID = h.Get("X-Tripo-Task-Id") },
	}
	if err := c.doOpenAI(ctx, http.MethodPost, "/openai/chat/completions", body, &completion, opts); err != nil {
		return nil, err
	}
	return &completion, nil
}

// StreamChatCompletion is CreateChatCompletion with a streamed reply of up to
// 300 seconds. It passes every chunk to onChunk, which may be nil, and
// returns the assembled reply, including tool calls and usage.
//
// Cancelling ctx stops the stream, but what was generated is still billed.
func (c *Client) StreamChatCompletion(ctx context.Context, params ChatCompletionParams, onChunk func(*ChatChunk)) (*ChatCompletion, error) {
	body, err := chatPayload("StreamChatCompletion", params)
	if err != nil {
		return nil, err
	}
	body["stream"] = true
	body["stream_options"] = map[string]bool{"include_usage": true}
	var completion ChatCompletion
	opts := requestOptions{
		timeout:  maxDuration(c.timeout, chatStreamTimeout),
		onHeader: func(h http.Header) { completion.TaskID = h.Get("X-Tripo-Task-Id") },
		onStream: func(r io.Reader) error { return readChatStream(r, onChunk, &completion) },
	}
	if err := c.doOpenAI(ctx, http.MethodPost, "/openai/chat/completions", body, &completion, opts); err != nil {
		return nil, err
	}
	return &completion, nil
}

func chatPayload(method string, params ChatCompletionParams) (map[string]interface{}, error) {
	if strings.TrimSpace(params.Model) == "" {
		return nil, fmt.Errorf("tripo3d: %s: Model is required (see ListChatModels)", method)
	}
	if len(params.Messages) == 0 {
		return nil, fmt.Errorf("tripo3d: %s: Messages is required", method)
	}
	return buildPayload(params, params.Extra)
}

// doOpenAI performs a request whose response has no envelope.
func (c *Client) doOpenAI(ctx context.Context, method, path string, body, out interface{}, opts requestOptions) error {
	opts.openAI = true
	data, status, err := c.execute(ctx, method, path, body, opts)
	if err != nil || data == nil {
		return err
	}
	if status < 200 || status >= 300 {
		// Failures before the chat handler use the regular envelope.
		var apiErr *APIError
		if err := parseEnvelope(data, status, nil); errors.As(err, &apiErr) {
			return apiErr
		}
		return &RequestError{Message: "unexpected response", StatusCode: status, Body: string(data)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &RequestError{Message: fmt.Sprintf("malformed response: %v", err), StatusCode: status, Body: string(data), Err: err}
	}
	return nil
}

// parseChatError returns nil if data is not an OpenAI error object.
func parseChatError(data []byte, status int, requestID string) *ChatError {
	var body struct {
		Error *struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			Message string `json:"message"`
			Param   string `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &body) != nil || body.Error == nil {
		return nil
	}
	e := body.Error
	return &ChatError{Code: e.Code, Type: e.Type, Message: e.Message, Param: e.Param, StatusCode: status, RequestID: requestID}
}

// readChatStream reads chunks until "data: [DONE]" and assembles the reply.
// Every event is a single data line; the last one has no blank line after it.
func readChatStream(r io.Reader, onChunk func(*ChatChunk), completion *ChatCompletion) error {
	reader := bufio.NewReader(r)
	message := ChatMessage{Role: ChatRoleAssistant}
	var content, reasoning strings.Builder
	var finishReason string
	for {
		line, readErr := reader.ReadString('\n')
		if data := strings.TrimSpace(strings.TrimPrefix(line, "data:")); strings.HasPrefix(line, "data:") && data != "" {
			if data == "[DONE]" {
				message.Content, message.ReasoningContent = content.String(), reasoning.String()
				completion.Choices = []ChatChoice{{Message: message, FinishReason: finishReason}}
				return nil
			}
			if chatErr := parseChatError([]byte(data), http.StatusOK, ""); chatErr != nil {
				return chatErr
			}
			var chunk ChatChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				return newRequestError(fmt.Sprintf("malformed stream event: %v", err), http.StatusOK, data, err, true)
			}
			if chunk.ID != "" {
				completion.ID, completion.Created, completion.Model = chunk.ID, chunk.Created, chunk.Model
			}
			if chunk.Usage != nil {
				completion.Usage = chunk.Usage
			}
			if len(chunk.Choices) > 0 {
				choice := chunk.Choices[0]
				content.WriteString(choice.Delta.Content)
				reasoning.WriteString(choice.Delta.ReasoningContent)
				message.ToolCalls = mergeToolCalls(message.ToolCalls, choice.Delta.ToolCalls)
				if choice.FinishReason != "" {
					finishReason = choice.FinishReason
				}
			}
			if onChunk != nil {
				onChunk(&chunk)
			}
		}
		if readErr != nil {
			return newRequestError(fmt.Sprintf("the event stream ended early: %v", readErr), http.StatusOK, "", readErr, true)
		}
	}
}

// mergeToolCalls appends fragments to the calls they belong to.
func mergeToolCalls(calls []ChatToolCall, deltas []ChatToolCallDelta) []ChatToolCall {
	for _, delta := range deltas {
		// The index only ever grows by one, so anything else is a new call.
		if delta.Index < 0 || delta.Index >= len(calls) {
			calls = append(calls, ChatToolCall{Type: "function"})
			delta.Index = len(calls) - 1
		}
		call := &calls[delta.Index]
		if delta.ID != "" {
			call.ID = delta.ID
		}
		if delta.Function.Name != "" {
			call.Function.Name = delta.Function.Name
		}
		call.Function.Arguments += delta.Function.Arguments
	}
	return calls
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

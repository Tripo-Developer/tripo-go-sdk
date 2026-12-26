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

// segmentMaskTimeout replaces a shorter ClientOptions.Timeout while the
// server runs a model: drawing a mask can take over three minutes.
const segmentMaskTimeout = 5 * time.Minute

// SegmentMaskSessionParams are the parameters for
// POST /v3/mesh/segment-mask/sessions.
type SegmentMaskSessionParams struct {
	// Image is a file_token or URL. Use a square image: masks are square, and
	// do not line up with the pixels of any other shape.
	Image string `json:"image"`

	// AutoAnalyze makes the model open the conversation with a suggested
	// split, which is billed as one turn. The server defaults to true.
	AutoAnalyze *bool `json:"auto_analyze,omitempty"`

	Extra map[string]interface{} `json:"-"`
}

// SegmentMaskSession is a conversation that produces segmentation masks.
type SegmentMaskSession struct {
	// SessionID is also a task_id. Once the session has finished with a
	// chosen mask, it can be used as SegmentMeshParams.RefImage.
	SessionID string `json:"session_id"`
	// Status is "ready" (no mask yet), "awaiting_confirm" (at least one mask)
	// or "closed".
	Status    string `json:"status"`
	TurnCount int64  `json:"turn_count"`
	MaxTurns  int64  `json:"max_turns"`
	MaxMasks  int64  `json:"max_masks"`
	// FinalMaskVersion is the chosen mask, or nil if there is none (yet).
	FinalMaskVersion *int64 `json:"final_mask_version"`
	// ExpiresAt and CreatedAt are ISO 8601 timestamps. A session that is
	// still open at ExpiresAt fails and is billed for what it used.
	ExpiresAt string               `json:"expires_at"`
	CreatedAt string               `json:"created_at"`
	Masks     []SegmentMask        `json:"masks"`
	Messages  []SegmentMaskMessage `json:"messages"`
}

// SegmentMask is one mask version of a SegmentMaskSession.
type SegmentMask struct {
	Version int64 `json:"version"`
	// MaskURL is a PNG that fills each part with its own color.
	MaskURL string `json:"mask_url"`
	// Prompt lists the part labels used for this version.
	Prompt    string `json:"prompt"`
	CreatedAt string `json:"created_at"`
}

// SegmentMaskMessage is one entry of a session's conversation.
type SegmentMaskMessage struct {
	// Role is "user" or "assistant".
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

// SegmentMaskReply.Type values.
const (
	// SegmentMaskReplyText is a text answer without a mask.
	SegmentMaskReplyText = "reply"
	// SegmentMaskReplyMask carries a new mask version.
	SegmentMaskReplyMask = "mask"
	// SegmentMaskReplyMaskFailed means drawing the mask failed; send the
	// message again to retry.
	SegmentMaskReplyMaskFailed = "mask_failed"
	// SegmentMaskReplyLimitReached means the session used up its masks or
	// turns. The server has finished it and chosen the latest mask.
	SegmentMaskReplyLimitReached = "limit_reached"
)

// SegmentMaskReply is the answer to Client.SendSegmentMaskMessage.
type SegmentMaskReply struct {
	// Type is one of the SegmentMaskReply constants.
	Type           string `json:"type"`
	AssistantReply string `json:"assistant_reply"`

	// MaskVersion and MaskURL are set when the reply carries a mask.
	MaskVersion int64  `json:"mask_version,omitempty"`
	MaskURL     string `json:"mask_url,omitempty"`

	// The remaining fields are set for SegmentMaskReplyLimitReached only.
	// LimitReason is "max_masks" or "max_turns"; the others are as in
	// SegmentMaskResult.
	LimitReason    string     `json:"limit_reason,omitempty"`
	TaskStatus     TaskStatus `json:"task_status,omitempty"`
	Masks          int64      `json:"masks,omitempty"`
	LLMTurns       int64      `json:"llm_turns,omitempty"`
	ChargedCredits float64    `json:"charged_credits,omitempty"`
}

// SegmentMaskResult is the settlement of a finished session.
type SegmentMaskResult struct {
	SessionID string `json:"session_id"`
	// TaskStatus is TaskStatusSuccess when a mask was chosen and
	// TaskStatusCancelled otherwise.
	TaskStatus TaskStatus `json:"task_status"`
	// MaskVersion and MaskURL describe the chosen mask, if any.
	MaskVersion int64  `json:"mask_version,omitempty"`
	MaskURL     string `json:"mask_url,omitempty"`
	// Masks and LLMTurns are the billed number of masks and turns.
	Masks          int64   `json:"masks"`
	LLMTurns       int64   `json:"llm_turns"`
	ChargedCredits float64 `json:"charged_credits"`
}

// CreateSegmentMaskSession calls POST /v3/mesh/segment-mask/sessions, opening
// a conversation that turns an image and plain-language instructions into a
// segmentation mask.
//
// The server reserves 200 credits and returns the unused part when the
// session ends, so always end it with FinishSegmentMaskSession. A session
// expires 20 minutes after creation.
func (c *Client) CreateSegmentMaskSession(ctx context.Context, params SegmentMaskSessionParams) (*SegmentMaskSession, error) {
	if strings.TrimSpace(params.Image) == "" {
		return nil, errors.New("tripo3d: CreateSegmentMaskSession: Image is required (url or file_token)")
	}
	body, err := buildPayload(params, params.Extra)
	if err != nil {
		return nil, err
	}
	var session SegmentMaskSession
	opts := requestOptions{timeout: c.segmentMaskTimeout()}
	if err := c.doJSONWith(ctx, http.MethodPost, "/mesh/segment-mask/sessions", body, &session, opts); err != nil {
		return nil, err
	}
	return &session, nil
}

// GetSegmentMaskSession calls GET /v3/mesh/segment-mask/sessions/{session_id}
// and returns every mask version and message so far.
func (c *Client) GetSegmentMaskSession(ctx context.Context, sessionID string) (*SegmentMaskSession, error) {
	if sessionID == "" {
		return nil, errors.New("tripo3d: GetSegmentMaskSession: sessionID is required")
	}
	var session SegmentMaskSession
	if err := c.doJSON(ctx, http.MethodGet, segmentMaskPath(sessionID, ""), nil, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

// SegmentMaskMessageOptions configures Client.SendSegmentMaskMessage.
type SegmentMaskMessageOptions struct {
	// OnProgress, if set, streams the response and is called with the
	// assistant's interim text while the mask is being drawn.
	OnProgress func(assistantReply string)
}

// SendSegmentMaskMessage calls
// POST /v3/mesh/segment-mask/sessions/{session_id}/messages, sending an
// instruction of at most 4,000 characters, and waits for the answer. Drawing
// a mask usually takes 30 to 90 seconds, so the request may run for 5 minutes
// even if ClientOptions.Timeout is shorter.
//
// A session handles one message at a time and rejects others meanwhile. If
// the call fails with RequestError.Indeterminate, look the outcome up with
// GetSegmentMaskSession before sending the message again.
func (c *Client) SendSegmentMaskMessage(ctx context.Context, sessionID, content string, opts SegmentMaskMessageOptions) (*SegmentMaskReply, error) {
	if sessionID == "" {
		return nil, errors.New("tripo3d: SendSegmentMaskMessage: sessionID is required")
	}
	if strings.TrimSpace(content) == "" {
		return nil, errors.New("tripo3d: SendSegmentMaskMessage: content is required")
	}
	var reply SegmentMaskReply
	body := map[string]interface{}{"content": content}
	reqOpts := requestOptions{timeout: c.segmentMaskTimeout()}
	if opts.OnProgress != nil {
		body["stream"] = true
		reqOpts.onStream = func(r io.Reader) error {
			return readSegmentMaskStream(r, opts.OnProgress, &reply)
		}
	}
	if err := c.doJSONWith(ctx, http.MethodPost, segmentMaskPath(sessionID, "/messages"), body, &reply, reqOpts); err != nil {
		return nil, err
	}
	return &reply, nil
}

// FinishSegmentMaskSession calls
// POST /v3/mesh/segment-mask/sessions/{session_id}/finish, ending the session
// and settling its cost: 15 credits per mask plus 4 per turn, at most 200.
//
// maskVersion chooses the mask to keep. Pass nil to end the session without
// one, which cannot be undone. Calling it again returns the same result.
func (c *Client) FinishSegmentMaskSession(ctx context.Context, sessionID string, maskVersion *int64) (*SegmentMaskResult, error) {
	if sessionID == "" {
		return nil, errors.New("tripo3d: FinishSegmentMaskSession: sessionID is required")
	}
	body := map[string]interface{}{}
	if maskVersion != nil {
		if *maskVersion < 1 {
			return nil, fmt.Errorf("tripo3d: FinishSegmentMaskSession: maskVersion must be positive, got %d", *maskVersion)
		}
		body["mask_version"] = *maskVersion
	}
	var result SegmentMaskResult
	opts := requestOptions{idempotent: true}
	if err := c.doJSONWith(ctx, http.MethodPost, segmentMaskPath(sessionID, "/finish"), body, &result, opts); err != nil {
		return nil, err
	}
	return &result, nil
}

func segmentMaskPath(sessionID, suffix string) string {
	return "/mesh/segment-mask/sessions/" + pathEscape(sessionID) + suffix
}

func (c *Client) segmentMaskTimeout() time.Duration {
	if c.timeout > segmentMaskTimeout {
		return c.timeout
	}
	return segmentMaskTimeout
}

// readSegmentMaskStream reads server-sent events until the one that carries
// the final reply, passing interim text to onProgress.
func readSegmentMaskStream(r io.Reader, onProgress func(string), reply *SegmentMaskReply) error {
	reader := bufio.NewReader(r)
	var event, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return newRequestError(fmt.Sprintf("the event stream ended without a result: %v", err), http.StatusOK, "", err, true)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			data += strings.TrimSpace(line[len("data:"):])
		case line == "" && data != "":
			switch event {
			case "progress":
				var progress SegmentMaskReply
				if json.Unmarshal([]byte(data), &progress) == nil {
					onProgress(progress.AssistantReply)
				}
			case "error":
				apiErr := &APIError{StatusCode: http.StatusOK}
				var env envelope
				if err := json.Unmarshal([]byte(data), &env); err != nil {
					apiErr.Message = data
				} else {
					apiErr.Code, apiErr.Message = env.Code, env.Message
					apiErr.Suggestion, apiErr.RequestID = env.Suggestion, env.RequestID
				}
				return apiErr
			default:
				if err := json.Unmarshal([]byte(data), reply); err != nil {
					return newRequestError(fmt.Sprintf("malformed stream event: %v", err), http.StatusOK, data, err, true)
				}
				return nil
			}
			event, data = "", ""
		}
	}
}

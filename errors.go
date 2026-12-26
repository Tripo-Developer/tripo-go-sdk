package tripo3d

import (
	"errors"
	"fmt"
	"time"
)

// ErrFilesExpired is wrapped by the error Client.DownloadModel returns for a
// task whose output files the server has already deleted.
var ErrFilesExpired = errors.New("output files have expired and were deleted by the server")

// APIError is a well-formed `{ code, message, suggestion }` error envelope
// with a non-zero `code`, as returned by the Tripo3D API.
type APIError struct {
	Code       int
	Message    string
	Suggestion string
	StatusCode int
	// RequestID identifies the failed request; quote it when contacting
	// Tripo3D support.
	RequestID string
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("tripo3d: API error (code=%d)", e.Code)
	if e.Message != "" {
		s += ": " + e.Message
	}
	if e.Suggestion != "" {
		s += " — " + e.Suggestion
	}
	if e.RequestID != "" {
		s += " (request_id=" + e.RequestID + ")"
	}
	return s
}

// ChatError is an error reported by the chat endpoints, which use the OpenAI
// error format instead of the one behind APIError.
type ChatError struct {
	// Code is a string such as "model_not_found"; see the ChatError
	// constants. Some errors carry only a Type.
	Code    string
	Type    string
	Message string
	// Param names the rejected request field, if any.
	Param string
	// StatusCode is 200 when the model failed after streaming had started.
	StatusCode int
	// RequestID identifies the failed request; quote it when contacting
	// Tripo3D support.
	RequestID string
}

func (e *ChatError) Error() string {
	code := e.Code
	if code == "" {
		code = e.Type
	}
	s := fmt.Sprintf("tripo3d: chat error (%s): %s", code, e.Message)
	if e.Param != "" {
		s += " (param=" + e.Param + ")"
	}
	if e.RequestID != "" {
		s += " (request_id=" + e.RequestID + ")"
	}
	return s
}

// RequestError is a transport-level failure: a network error, a non-2xx
// status without a parseable error envelope, or a malformed response body.
type RequestError struct {
	Message    string
	StatusCode int
	Body       string
	Err        error

	// Indeterminate reports that the request may have been processed by the
	// server despite the failure. Resubmitting a billed task-creation
	// request in this state risks being charged twice; reconcile against
	// ListTasks first.
	Indeterminate bool
}

func (e *RequestError) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("tripo3d: request error: %s (HTTP %d)", e.Message, e.StatusCode)
	}
	return fmt.Sprintf("tripo3d: request error: %s", e.Message)
}

func (e *RequestError) Unwrap() error {
	return e.Err
}

// TaskError indicates a task reached a non-successful terminal state
// (failed / cancelled / banned / expired).
type TaskError struct {
	Task *Task
}

func (e *TaskError) Error() string {
	s := fmt.Sprintf("tripo3d: task %s ended with status %q", e.Task.TaskID, e.Task.Status)
	if e.Task.ErrorMessage != "" {
		s += ": " + e.Task.ErrorMessage
	}
	if e.Task.ErrorCode != 0 {
		s += fmt.Sprintf(" (error_code=%d)", e.Task.ErrorCode)
	}
	return s
}

// TimeoutError indicates WaitForTask exceeded the caller-supplied timeout.
type TimeoutError struct {
	TaskID  string
	Timeout time.Duration
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("tripo3d: timed out after %s waiting for task %s", e.Timeout, e.TaskID)
}

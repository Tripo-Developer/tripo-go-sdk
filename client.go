// Package tripo3d is the official Go SDK for the Tripo3D v3 API
// (https://developers.tripo3d.ai/en/docs/introduction) — an AI 3D
// generation platform covering text-to-3D, image-to-3D, multiview-to-3D,
// re-texturing, mesh editing, auto-rigging, and animation retargeting.
//
// Global API base URL: https://openapi.tripo3d.ai/v3
// China API base URL:  https://openapi.tripo3d.com/v3
//
//	client, err := tripo3d.NewClient(tripo3d.ClientOptions{}) // reads TRIPO_API_KEY
//	taskID, err := client.TextToModel(ctx, tripo3d.TextToModelParams{Prompt: "a cute cat"})
//	task, err := client.WaitForTask(ctx, taskID, tripo3d.WaitOptions{})
//	fmt.Println(task.PrimaryModelURL())
package tripo3d

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ClientOptions configures a Client. All fields are optional; APIKey falls
// back to the TRIPO_API_KEY environment variable when unset.
type ClientOptions struct {
	// APIKey authenticates requests. Falls back to the TRIPO_API_KEY
	// environment variable when empty.
	APIKey string
	// BaseURL overrides the API endpoint. Defaults to DefaultBaseURL.
	BaseURL string
	// HTTPClient overrides the underlying *http.Client. Defaults to
	// http.DefaultClient's zero value (a fresh client with no timeout of
	// its own — per-request timeouts are enforced via Timeout instead).
	HTTPClient *http.Client
	// Timeout bounds each individual HTTP request (not the whole
	// WaitForTask polling loop). Defaults to 60s.
	Timeout time.Duration
	// Retries is the number of extra attempts made on transient network
	// errors or 5xx/429 responses. Defaults to 2.
	//
	// Quirk: because Go's zero value for int is 0, and 0 is also a
	// perfectly valid "use the default" sentinel here, pass -1 to
	// explicitly disable retries.
	Retries int
	// UserAgent overrides the default "tripo3d-sdk-go/<version>" header.
	UserAgent string
}

// Client is the entry point for the Tripo3D v3 API.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	timeout    time.Duration
	retries    int
	userAgent  string
}

// SDKVersion is the current tripo3d-sdk-go release version, also used as
// part of the default User-Agent header.
const SDKVersion = "0.6.0"

// NewClient builds a Client, reading TRIPO_API_KEY from the environment
// when opts.APIKey is empty.
func NewClient(opts ClientOptions) (*Client, error) {
	apiKey := opts.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("TRIPO_API_KEY")
	}
	if apiKey == "" {
		return nil, errors.New("tripo3d: an API key is required; set ClientOptions.APIKey or the TRIPO_API_KEY environment variable")
	}

	baseURL := opts.BaseURL
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	retries := opts.Retries
	switch {
	case retries == 0:
		retries = 2
	case retries < 0:
		retries = 0
	}

	userAgent := opts.UserAgent
	if userAgent == "" {
		userAgent = "tripo3d-sdk-go/" + SDKVersion
	}

	return &Client{
		apiKey:     apiKey,
		baseURL:    baseURL,
		httpClient: httpClient,
		timeout:    timeout,
		retries:    retries,
		userAgent:  userAgent,
	}, nil
}

// ─────────────────────────────── Account ───────────────────────────────────

// GetBalance calls GET /v3/account/balance.
func (c *Client) GetBalance(ctx context.Context) (*Balance, error) {
	var balance Balance
	if err := c.doJSON(ctx, http.MethodGet, "/account/balance", nil, &balance); err != nil {
		return nil, err
	}
	return &balance, nil
}

// MaxUsageLimit is the most records GET /v3/account/usage returns per call.
const MaxUsageLimit = 200

// UsageOptions pages through GET /v3/account/usage. The zero value returns
// the server default of the 50 most recent records.
type UsageOptions struct {
	// Limit is the number of records to return, from 1 to MaxUsageLimit.
	Limit int
	// Offset skips that many of the most recent records.
	Offset int
}

// GetUsage calls GET /v3/account/usage and returns the credits consumed per
// task, newest first.
func (c *Client) GetUsage(ctx context.Context, opts UsageOptions) ([]UsageRecord, error) {
	if opts.Limit < 0 || opts.Limit > MaxUsageLimit {
		return nil, fmt.Errorf("tripo3d: GetUsage: Limit must be between 1 and %d, got %d", MaxUsageLimit, opts.Limit)
	}
	if opts.Offset < 0 {
		return nil, fmt.Errorf("tripo3d: GetUsage: Offset must not be negative, got %d", opts.Offset)
	}
	query := url.Values{}
	if opts.Limit > 0 {
		query.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Offset > 0 {
		query.Set("offset", strconv.Itoa(opts.Offset))
	}
	path := "/account/usage"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var records []UsageRecord
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &records); err != nil {
		return nil, err
	}
	return records, nil
}

// UsageHistoryOptions selects a page of GET /v3/account/usage/history.
type UsageHistoryOptions struct {
	// Start (inclusive) and End (exclusive) bound the task creation time.
	// They are required and may span at most 31 days.
	Start, End time.Time
	// PageSize is the number of records per page, from 1 to 100. The server
	// defaults to 100.
	PageSize int
	// Cursor is the NextCursor of the previous page. Keep Start and End
	// unchanged while paging.
	Cursor string
}

// GetUsageHistory calls GET /v3/account/usage/history and returns the tasks
// created in a time window with this API key, newest first. Unlike GetUsage
// it lists successful tasks only. The server allows 60 calls per minute.
func (c *Client) GetUsageHistory(ctx context.Context, opts UsageHistoryOptions) (*UsageHistoryPage, error) {
	if opts.Start.IsZero() || opts.End.IsZero() {
		return nil, errors.New("tripo3d: GetUsageHistory: Start and End are required")
	}
	query := url.Values{}
	query.Set("start_time", opts.Start.Format(time.RFC3339Nano))
	query.Set("end_time", opts.End.Format(time.RFC3339Nano))
	if opts.PageSize != 0 {
		query.Set("page_size", strconv.Itoa(opts.PageSize))
	}
	if opts.Cursor != "" {
		query.Set("cursor", opts.Cursor)
	}
	var page UsageHistoryPage
	if err := c.doJSON(ctx, http.MethodGet, "/account/usage/history?"+query.Encode(), nil, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// ─────────────────────────────── Files ─────────────────────────────────────

// UploadFile calls POST /v3/files, uploading a raw file and returning its
// file_token.
func (c *Client) UploadFile(ctx context.Context, data []byte, filename, contentType string) (*UploadedFile, error) {
	if filename == "" {
		filename = "upload.bin"
	}
	var uploaded UploadedFile
	if err := c.doMultipart(ctx, "/files", "file", filename, contentType, data, &uploaded); err != nil {
		return nil, err
	}
	return &uploaded, nil
}

// PresignUpload calls POST /v3/files/presign, reserving a file_token and a
// URL to PUT the file to. format is the file extension, such as "glb" or
// "png"; a leading dot is ignored. Most callers want UploadLargeFile, which
// also performs the PUT.
func (c *Client) PresignUpload(ctx context.Context, format string) (*PresignedUpload, error) {
	format = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	if format == "" {
		return nil, errors.New("tripo3d: PresignUpload: format (file extension) is required")
	}
	var presigned PresignedUpload
	if err := c.doJSON(ctx, http.MethodPost, "/files/presign", map[string]string{"format": format}, &presigned); err != nil {
		return nil, err
	}
	return &presigned, nil
}

// UploadLargeFile uploads size bytes from body straight to storage and
// returns the file's token. It is the recommended upload path for files
// over 60 MB, and the file never passes through the API server.
//
// format is the file extension, such as "glb". The storage service needs
// the exact size up front, so for a file on disk pass the *os.File and its
// Stat().Size(). The upload is bounded by ctx only, not
// ClientOptions.Timeout, and is not retried: body cannot be replayed.
func (c *Client) UploadLargeFile(ctx context.Context, body io.Reader, size int64, format string) (*UploadedFile, error) {
	if body == nil {
		return nil, errors.New("tripo3d: UploadLargeFile: body is required")
	}
	if size <= 0 {
		return nil, fmt.Errorf("tripo3d: UploadLargeFile: size must be positive, got %d", size)
	}
	presigned, err := c.PresignUpload(ctx, format)
	if err != nil {
		return nil, err
	}
	if err := c.putRaw(ctx, presigned.PresignedURL, body, size); err != nil {
		return nil, err
	}
	return &UploadedFile{FileToken: presigned.FileToken}, nil
}

// ────────────────────────── Task management ────────────────────────────────

// GetTask calls GET /v3/tasks/{task_id}.
func (c *Client) GetTask(ctx context.Context, taskID string) (*Task, error) {
	if taskID == "" {
		return nil, errors.New("tripo3d: GetTask: taskID is required")
	}
	var task Task
	if err := c.doJSON(ctx, http.MethodGet, "/tasks/"+pathEscape(taskID), nil, &task); err != nil {
		return nil, err
	}
	return &task, nil
}

// MaxListTasks is the most task IDs POST /v3/tasks/list accepts per call.
const MaxListTasks = 100

// ListTasks calls POST /v3/tasks/list to batch-query up to MaxListTasks
// tasks in one round trip. IDs the server cannot find are reported in
// TaskList.Missed rather than as an error.
func (c *Client) ListTasks(ctx context.Context, taskIDs []string) (*TaskList, error) {
	if len(taskIDs) == 0 {
		return nil, errors.New("tripo3d: ListTasks: taskIDs must be non-empty")
	}
	if len(taskIDs) > MaxListTasks {
		return nil, fmt.Errorf("tripo3d: ListTasks: at most %d task IDs per call, got %d", MaxListTasks, len(taskIDs))
	}
	var result TaskList
	body := map[string]interface{}{"task_ids": taskIDs}
	if err := c.doJSON(ctx, http.MethodPost, "/tasks/list", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// WaitOptions configures Client.WaitForTask.
type WaitOptions struct {
	// PollInterval is the delay between polling attempts. Defaults to 2s.
	PollInterval time.Duration
	// Timeout bounds the overall polling loop. Zero means wait
	// indefinitely (until ctx is cancelled).
	Timeout time.Duration
	// IgnoreFailure, when true, returns the task even if its terminal
	// status isn't "success", instead of returning a *TaskError.
	IgnoreFailure bool
	// OnProgress, if set, is invoked after every poll (including the
	// final one) with the latest task snapshot.
	OnProgress func(*Task)
}

// WaitForTask polls GET /v3/tasks/{task_id} until the task reaches a
// terminal state, or the context is cancelled / opts.Timeout elapses.
//
// By default, a non-"success" terminal status is surfaced as a *TaskError;
// set opts.IgnoreFailure to receive the task without an error instead.
func (c *Client) WaitForTask(ctx context.Context, taskID string, opts WaitOptions) (*Task, error) {
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	started := time.Now()

	for {
		task, err := c.GetTask(ctx, taskID)
		if err != nil {
			return nil, err
		}
		if opts.OnProgress != nil {
			opts.OnProgress(task)
		}

		if task.Status.IsTerminal() {
			if !opts.IgnoreFailure && !task.Status.IsSuccess() {
				return task, &TaskError{Task: task}
			}
			return task, nil
		}

		if opts.Timeout > 0 && time.Since(started) >= opts.Timeout {
			return nil, &TimeoutError{TaskID: taskID, Timeout: opts.Timeout}
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// ────────────────────────────── Downloads ───────────────────────────────────

// DownloadModel fetches the primary model URL of a completed task.
// Returns (nil, nil) when the task has no model output, and an error wrapping
// ErrFilesExpired when its files have been deleted.
func (c *Client) DownloadModel(ctx context.Context, task *Task) (*DownloadedModel, error) {
	u := task.PrimaryModelURL()
	if u == "" {
		if task != nil && task.FilesExpired {
			return nil, fmt.Errorf("tripo3d: DownloadModel: task %s: %w", task.TaskID, ErrFilesExpired)
		}
		return nil, nil
	}
	data, contentType, err := c.getRaw(ctx, u)
	if err != nil {
		return nil, err
	}
	return &DownloadedModel{URL: u, ContentType: contentType, Data: data}, nil
}

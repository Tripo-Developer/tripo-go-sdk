package tripo3d

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// envelope is the standard `{ code, data, message, suggestion }` response
// wrapper used by every Tripo3D v3 endpoint.
type envelope struct {
	Code       int             `json:"code"`
	Data       json.RawMessage `json:"data,omitempty"`
	Message    string          `json:"message,omitempty"`
	Suggestion string          `json:"suggestion,omitempty"`
	RequestID  string          `json:"request_id,omitempty"`
}

// ObjectRef is a bucket/key pair for pre-uploaded assets (STS-style upload).
type ObjectRef struct {
	Bucket string `json:"bucket"`
	Key    string `json:"key"`
}

// FileDescriptor is the shape accepted by every endpoint that takes an
// image or model file as input. Exactly one of Ref, FileToken, URL, or
// Object should normally be set.
type FileDescriptor struct {
	// Ref is a bare reference whose kind the server infers: a public URL, a
	// file_token from Client.UploadFile, or the task_id of an earlier
	// generation task whose output should be reused. It marshals as a plain
	// JSON string, the form the v3 API documents.
	Ref       string     `json:"-"`
	FileToken string     `json:"file_token,omitempty"`
	URL       string     `json:"url,omitempty"`
	Object    *ObjectRef `json:"object,omitempty"`
	Type      string     `json:"type,omitempty"`
}

// IsEmpty reports whether none of the descriptor's fields are populated.
func (f FileDescriptor) IsEmpty() bool {
	return f.Ref == "" && f.FileToken == "" && f.URL == "" && f.Object == nil
}

// MarshalJSON emits a bare string for a Ref-only descriptor (and for an
// empty one, which the multiview endpoints use to skip a view), and the
// explicit object form otherwise.
func (f FileDescriptor) MarshalJSON() ([]byte, error) {
	if f.Ref != "" {
		return json.Marshal(f.Ref)
	}
	if f.IsEmpty() {
		return []byte(`""`), nil
	}
	type alias FileDescriptor
	return json.Marshal(alias(f))
}

// UnmarshalJSON accepts either the bare string form or the object form.
func (f *FileDescriptor) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*f = FileDescriptor{Ref: s}
		return nil
	}
	type alias FileDescriptor
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*f = FileDescriptor(a)
	return nil
}

// File builds a FileDescriptor from a bare reference — a URL, a
// file_token, or a task_id — and lets the server infer which it is.
func File(ref string) FileDescriptor {
	return FileDescriptor{Ref: ref}
}

// FileURL builds a FileDescriptor that explicitly references a publicly
// accessible image or model URL.
func FileURL(url string) FileDescriptor {
	return FileDescriptor{URL: url}
}

// FileToken builds a FileDescriptor that explicitly references a token
// returned by Client.UploadFile.
func FileToken(token string) FileDescriptor {
	return FileDescriptor{FileToken: token}
}

// ViewImage is one entry of the view-key image list accepted by
// MultiviewToModelParams.Views and TexturePrompt.Images. It marshals as a
// single-key object such as {"front": "file_abc"}.
type ViewImage struct {
	// View is ViewFront, ViewLeft, ViewBack, or ViewRight.
	View  string
	Image FileDescriptor
}

// MarshalJSON emits the {"<view>": <image>} form.
func (v ViewImage) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]FileDescriptor{v.View: v.Image})
}

// validateViews checks a view-key list: known views only, no repeats, the
// front view present, and at least two views in total.
func validateViews(views []ViewImage) error {
	seen := map[string]bool{}
	for _, v := range views {
		switch v.View {
		case ViewFront, ViewLeft, ViewBack, ViewRight:
		default:
			return fmt.Errorf("unknown view %q", v.View)
		}
		if seen[v.View] {
			return fmt.Errorf("view %q given more than once", v.View)
		}
		if v.Image.IsEmpty() {
			return fmt.Errorf("view %q has no image", v.View)
		}
		seen[v.View] = true
	}
	if !seen[ViewFront] {
		return errors.New("the front view is required")
	}
	if len(views) < 2 {
		return errors.New("at least 2 views are required")
	}
	return nil
}

// MultiviewPrompt is a single per-view edit instruction for
// Client.EditMultiview.
type MultiviewPrompt struct {
	// Prompt describes the desired change, e.g. "change the shirt color to
	// red".
	Prompt string `json:"prompt"`
	// View is the angle to apply the edit to: ViewFront, ViewLeft,
	// ViewBack, or ViewRight.
	View string `json:"view"`
}

// Task is a task snapshot as returned by GET /v3/tasks/{task_id} and
// POST /v3/tasks/list.
type Task struct {
	TaskID   string          `json:"task_id"`
	Type     string          `json:"type"`
	Status   TaskStatus      `json:"status"`
	Progress int             `json:"progress,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	Output   *TaskOutput     `json:"output,omitempty"`

	// CreditsConsumed is a decimal with up to two places (e.g. 48.00), so
	// it is deliberately a float rather than an integer — VIP discounts
	// produce fractional values that integer parsing would truncate.
	CreditsConsumed float64 `json:"credits_consumed,omitempty"`

	// CostAmount is the same charge as a decimal string in Currency, e.g.
	// "2.80" and "CNY".
	CostAmount string `json:"cost_amount,omitempty"`
	Currency   string `json:"currency,omitempty"`

	// Metadata and ExternalTaskID are the labels the task was created with.
	// Metadata holds up to 16 pairs: keys are at most 40 lower-case letters,
	// digits or underscores and start with a letter, and values are 1 to 128
	// characters without "@". ExternalTaskID is 1 to 64 letters, digits or
	// any of "_.:-".
	Metadata       map[string]string `json:"metadata,omitempty"`
	ExternalTaskID string            `json:"external_task_id,omitempty"`

	// CreatedAt and CompletedAt are ISO 8601 timestamps. CompletedAt is
	// empty until the task reaches a terminal status.
	CreatedAt   string `json:"created_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty"`

	RunningLeftTime int64 `json:"running_left_time,omitempty"`
	QueuingNum      int64 `json:"queuing_num,omitempty"`

	// ErrorCode and ErrorMessage are populated when Status is
	// TaskStatusFailed.
	ErrorCode    int64  `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`

	// FilesExpired reports that the server has deleted the output files,
	// which happens about 7 days after creation. Status stays "success" but
	// Output is nil.
	FilesExpired bool `json:"files_expired,omitempty"`
	// FilesExpireAt is the ISO 8601 time the output files are deleted.
	FilesExpireAt string `json:"files_expire_at,omitempty"`

	// Raw holds the complete, unparsed JSON object for this task, so callers
	// can reach fields this struct doesn't model yet.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the known fields while also retaining the full raw
// payload in Raw, so newly added API fields remain accessible.
func (t *Task) UnmarshalJSON(data []byte) error {
	type alias Task
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*t = Task(a)
	t.Raw = append(json.RawMessage{}, data...)
	return nil
}

// PrimaryModelURL returns the best-effort "main" model URL for this task,
// checking the common output fields in priority order. Returns "" if the
// task has no model output.
func (t *Task) PrimaryModelURL() string {
	if t == nil {
		return ""
	}
	return t.Output.PrimaryModelURL()
}

// TaskOutput is the `output` object of a completed task. Fields vary by
// task type, so everything is optional.
type TaskOutput struct {
	Model            string   `json:"model,omitempty"`
	ModelURL         string   `json:"model_url,omitempty"`
	ModelURLs        []string `json:"model_urls,omitempty"`
	BaseModel        string   `json:"base_model,omitempty"`
	PBRModel         string   `json:"pbr_model,omitempty"`
	RenderedImage    string   `json:"rendered_image,omitempty"`
	RenderedImageURL string   `json:"rendered_image_url,omitempty"`

	// GeneratedImageURL is the output of the text-to-image and
	// image-to-image endpoints. The 3D generation endpoints also populate
	// it with the reference image they synthesised internally.
	GeneratedImageURL string `json:"generated_image_url,omitempty"`

	// UVRenderURL is the UV layout preview image produced by Client.MeshUV.
	UVRenderURL string `json:"uv_render_url,omitempty"`

	// SegModelURL, MaskURL, Prompt, SegTaskID and ModelTaskID are produced
	// by Client.SmartSegment: the segmented model, the segmentation mask,
	// the part list it detected, and the IDs of the segmentation and
	// generation tasks it ran internally.
	//
	// A segment mask session also reports its chosen mask in MaskURL, along
	// with its MaskVersion.
	SegModelURL string `json:"seg_model_url,omitempty"`
	MaskURL     string `json:"mask_url,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
	SegTaskID   string `json:"seg_task_id,omitempty"`
	ModelTaskID string `json:"model_task_id,omitempty"`
	MaskVersion int64  `json:"mask_version,omitempty"`

	// DepthImageURL is the depth map produced by Client.ImageToDepth.
	DepthImageURL string `json:"depth_image_url,omitempty"`

	// Printable is the verdict of Client.PrintAutofix.
	Printable *Printable `json:"printable,omitempty"`

	// NormalizeScale and NormalizeTranslation describe how an external model
	// was normalized on import: normalized = original × NormalizeScale +
	// NormalizeTranslation. NormalizeTranslation is [x, y, z], or nil when
	// the server did not report it.
	NormalizeScale       *float64  `json:"normalize_scale,omitempty"`
	NormalizeTranslation []float64 `json:"normalize_translation,omitempty"`

	Riggable *bool  `json:"riggable,omitempty"`
	RigType  string `json:"rig_type,omitempty"`

	// Raw holds the complete, unparsed JSON object for this output.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the known fields while also retaining the full raw
// payload in Raw.
func (o *TaskOutput) UnmarshalJSON(data []byte) error {
	type alias TaskOutput
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*o = TaskOutput(a)
	o.Raw = append(json.RawMessage{}, data...)
	return nil
}

// PrimaryModelURL returns the best-effort "main" model URL, checking the
// common output fields in priority order. Safe to call on a nil receiver.
func (o *TaskOutput) PrimaryModelURL() string {
	if o == nil {
		return ""
	}
	if o.ModelURL != "" {
		return o.ModelURL
	}
	if o.Model != "" {
		return o.Model
	}
	if o.PBRModel != "" {
		return o.PBRModel
	}
	if o.BaseModel != "" {
		return o.BaseModel
	}
	if len(o.ModelURLs) > 0 {
		return o.ModelURLs[0]
	}
	if o.SegModelURL != "" {
		return o.SegModelURL
	}
	return ""
}

// IsRiggable reports the rig-check verdict, defaulting to false when unset.
func (o *TaskOutput) IsRiggable() bool {
	return o != nil && o.Riggable != nil && *o.Riggable
}

// Printable reports how suitable a model is for 3D printing.
type Printable struct {
	// Watertight is true when every part is closed.
	Watertight bool `json:"watertight"`
	// NonManifold counts the non-manifold vertices and edges.
	NonManifold int64 `json:"non_manifold"`
	// ThinwallRatio is the share of the surface thinner than 1 mm, from 0 to
	// 1, or -1 when the model is not watertight and it cannot be measured.
	ThinwallRatio float64 `json:"thinwall_ratio"`
}

// TaskList is the POST /v3/tasks/list response payload.
type TaskList struct {
	// Tasks maps each task_id the server found to its snapshot.
	Tasks map[string]Task `json:"tasks"`
	// Missed lists the requested IDs the server could not find: unknown,
	// expired, or created with a different API key. It is nil when every
	// task was found.
	Missed []string `json:"missed"`
}

// Balance is the GET /v3/account/balance response payload.
type Balance struct {
	Balance float64 `json:"balance"`
	Frozen  float64 `json:"frozen,omitempty"`

	// BalanceAmount and FrozenAmount are the same values as decimal strings
	// in Currency, e.g. "700.00" and "CNY".
	BalanceAmount string `json:"balance_amount,omitempty"`
	FrozenAmount  string `json:"frozen_amount,omitempty"`
	Currency      string `json:"currency,omitempty"`
}

// UploadedFile is the POST /v3/files response payload.
type UploadedFile struct {
	FileToken string `json:"file_token"`
}

// PresignedUpload is the POST /v3/files/presign response payload.
type PresignedUpload struct {
	// PresignedURL accepts a single HTTP PUT of the file body. It carries
	// its own signature, so the request must not send an Authorization
	// header.
	PresignedURL string `json:"presigned_url"`
	// FileToken refers to the uploaded file once the PUT has succeeded.
	FileToken string `json:"file_token"`
	// ExpiresIn is the expiry in seconds as reported by the server. It
	// currently does not match the signature's real lifetime, so upload
	// right away.
	ExpiresIn int `json:"expires_in"`
}

// UsageRecord is one entry of GET /v3/account/usage: the credits a single
// task consumed.
type UsageRecord struct {
	TaskID          string     `json:"task_id"`
	Type            string     `json:"type"`
	Status          TaskStatus `json:"status"`
	CreditsConsumed float64    `json:"credits_consumed"`
	// CostAmount is the same charge as a decimal string in Currency.
	CostAmount string `json:"cost_amount,omitempty"`
	Currency   string `json:"currency,omitempty"`
	// CreatedAt is an ISO 8601 timestamp.
	CreatedAt string `json:"created_at"`
}

// UsageHistoryPage is the GET /v3/account/usage/history response payload.
type UsageHistoryPage struct {
	Items []UsageHistoryRecord `json:"items"`
	// HasMore reports whether NextCursor leads to another page.
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

// UsageHistoryRecord is one successful task of a UsageHistoryPage.
type UsageHistoryRecord struct {
	TaskID string `json:"task_id"`
	Type   string `json:"type"`
	// ModelVersion is empty for task types without a model version.
	ModelVersion    string     `json:"model_version,omitempty"`
	Status          TaskStatus `json:"status"`
	CreditsConsumed float64    `json:"credits_consumed"`
	// CostAmount is the same charge as a decimal string in Currency.
	CostAmount string `json:"cost_amount"`
	Currency   string `json:"currency"`
	// CreatedAt and CompletedAt are ISO 8601 timestamps.
	CreatedAt   string `json:"created_at"`
	CompletedAt string `json:"completed_at,omitempty"`
	// Metadata and ExternalTaskID are the labels the task was created with.
	Metadata       map[string]string `json:"metadata,omitempty"`
	ExternalTaskID string            `json:"external_task_id,omitempty"`
}

// DownloadedModel is the result of Client.DownloadModel.
type DownloadedModel struct {
	URL         string
	ContentType string
	Data        []byte
}

// Extension returns the lower-case file extension of the downloaded model,
// without the leading dot (e.g. "glb", "fbx"), or "" if the URL carries
// none.
//
// Do not assume GLB: setting Quad on a generation task forces FBX output,
// and Client.ConvertModel emits whichever format was requested.
func (d *DownloadedModel) Extension() string {
	if d == nil {
		return ""
	}
	path := d.URL
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	i := strings.LastIndex(path, ".")
	if i < 0 {
		return ""
	}
	return strings.ToLower(path[i+1:])
}

// Filename returns a download-ready "<name>.<ext>" for this model, falling
// back to "glb" when the URL carries no extension.
func (d *DownloadedModel) Filename(name string) string {
	ext := d.Extension()
	if ext == "" {
		ext = "glb"
	}
	return name + "." + ext
}

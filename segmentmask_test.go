package tripo3d

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func sseServer(t *testing.T, events string) *Client {
	t.Helper()
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if body := readJSONBody(t, r); body["stream"] != true {
			t.Errorf("stream not requested: %v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, events)
	})
	return client
}

func TestSegmentMaskSessionLifecycle(t *testing.T) {
	var bodies []map[string]interface{}
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			bodies = append(bodies, readJSONBody(t, r))
		}
		session := map[string]interface{}{
			"session_id": "s1", "status": "ready", "turn_count": 1, "max_turns": 20, "max_masks": 8,
			"final_mask_version": nil, "expires_at": "x", "created_at": "y",
			"masks": []interface{}{}, "messages": []map[string]string{{"role": "assistant", "content": "hi"}},
		}
		var data interface{}
		switch r.Method + " " + r.URL.Path {
		case "POST /mesh/segment-mask/sessions", "GET /mesh/segment-mask/sessions/s1":
			data = session
		case "POST /mesh/segment-mask/sessions/s1/messages":
			data = map[string]interface{}{"type": "mask", "assistant_reply": "done", "mask_version": 1, "mask_url": "https://cdn/m.png"}
		case "POST /mesh/segment-mask/sessions/s1/finish":
			data = map[string]interface{}{"session_id": "s1", "task_status": "success", "mask_version": 1, "masks": 1, "llm_turns": 2, "charged_credits": 23}
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeJSON(w, 200, map[string]interface{}{"code": 0, "data": data})
	})
	ctx := context.Background()

	session, err := client.CreateSegmentMaskSession(ctx, SegmentMaskSessionParams{Image: "file_img", AutoAnalyze: Bool(false)})
	if err != nil || session.SessionID != "s1" || session.FinalMaskVersion != nil || session.Messages[0].Content != "hi" {
		t.Fatalf("create = %+v, %v", session, err)
	}
	reply, err := client.SendSegmentMaskMessage(ctx, "s1", "split it", SegmentMaskMessageOptions{})
	if err != nil || reply.Type != SegmentMaskReplyMask || reply.MaskVersion != 1 {
		t.Fatalf("send = %+v, %v", reply, err)
	}
	if _, err := client.GetSegmentMaskSession(ctx, "s1"); err != nil {
		t.Fatalf("get: %v", err)
	}
	result, err := client.FinishSegmentMaskSession(ctx, "s1", Int64(1))
	if err != nil || result.TaskStatus != TaskStatusSuccess || result.ChargedCredits != 23 {
		t.Fatalf("finish = %+v, %v", result, err)
	}
	if _, err := client.FinishSegmentMaskSession(ctx, "s1", nil); err != nil {
		t.Fatalf("finish without a mask: %v", err)
	}

	want := jsonValue(t, `[{"image":"file_img","auto_analyze":false},{"content":"split it"},{"mask_version":1},{}]`)
	got := make([]interface{}, len(bodies))
	for i, b := range bodies {
		got[i] = b
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bodies = %v", got)
	}
}

func TestSegmentMaskSessionRejectsInvalidParamsWithoutCallingTheAPI(t *testing.T) {
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request to %s", r.URL.Path)
	})
	ctx := context.Background()
	_, noImage := client.CreateSegmentMaskSession(ctx, SegmentMaskSessionParams{})
	_, noContent := client.SendSegmentMaskMessage(ctx, "s1", " ", SegmentMaskMessageOptions{})
	_, noSession := client.GetSegmentMaskSession(ctx, "")
	_, zeroVersion := client.FinishSegmentMaskSession(ctx, "s1", Int64(0))
	for name, err := range map[string]error{"image": noImage, "content": noContent, "session": noSession, "version": zeroVersion} {
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSendSegmentMaskMessageStreamsProgress(t *testing.T) {
	client := sseServer(t, "event: progress\r\ndata: {\"type\":\"progress\",\"assistant_reply\":\"drawing\"}\r\n\r\n: ping\n\n"+
		"event: mask\ndata: {\"type\":\"mask\",\"assistant_reply\":\"ok\",\"mask_version\":2,\"mask_url\":\"https://cdn/m.png\"}\n\n")
	var progress []string
	reply, err := client.SendSegmentMaskMessage(context.Background(), "s1", "go", SegmentMaskMessageOptions{
		OnProgress: func(text string) { progress = append(progress, text) },
	})
	if err != nil || reply.MaskVersion != 2 || reply.AssistantReply != "ok" {
		t.Fatalf("reply = %+v, %v", reply, err)
	}
	if !reflect.DeepEqual(progress, []string{"drawing"}) {
		t.Errorf("progress = %v", progress)
	}
}

func TestSendSegmentMaskMessageReportsStreamFailures(t *testing.T) {
	opts := SegmentMaskMessageOptions{OnProgress: func(string) {}}

	client := sseServer(t, "event: error\ndata: {\"type\":\"error\",\"code\":1008,\"message\":\"unavailable\"}\n\n")
	_, err := client.SendSegmentMaskMessage(context.Background(), "s1", "go", opts)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 1008 || apiErr.Message != "unavailable" {
		t.Errorf("error event: %v", err)
	}

	client = sseServer(t, "event: progress\ndata: {\"type\":\"progress\"}\n\n")
	_, err = client.SendSegmentMaskMessage(context.Background(), "s1", "go", opts)
	var reqErr *RequestError
	if !errors.As(err, &reqErr) || !reqErr.Indeterminate {
		t.Errorf("truncated stream: %v", err)
	}
}

func TestSegmentMaskRetriesAndTimeouts(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			writeJSON(w, 502, map[string]interface{}{})
			return
		}
		time.Sleep(50 * time.Millisecond)
		writeJSON(w, 200, map[string]interface{}{"code": 0, "data": map[string]interface{}{"session_id": "s1", "task_status": "cancelled"}})
	}))
	defer server.Close()
	client, err := NewClient(ClientOptions{APIKey: "k", BaseURL: server.URL, Retries: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// A message may have been billed, so a 502 must not be replayed.
	if _, err := client.SendSegmentMaskMessage(ctx, "s1", "go", SegmentMaskMessageOptions{}); err == nil || calls != 1 {
		t.Errorf("message: calls = %d, err = %v", calls, err)
	}
	// Finishing is idempotent and is replayed.
	calls = 0
	if _, err := client.FinishSegmentMaskSession(ctx, "s1", nil); err != nil || calls != 2 {
		t.Errorf("finish: calls = %d, err = %v", calls, err)
	}
	// Messages outlast a short client timeout.
	client.timeout = 10 * time.Millisecond
	if _, err := client.SendSegmentMaskMessage(ctx, "s1", "go", SegmentMaskMessageOptions{}); err != nil {
		t.Errorf("message with a short client timeout: %v", err)
	}
}

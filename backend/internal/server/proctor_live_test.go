package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func TestProctorLiveHubPublishAndReplay(t *testing.T) {
	h := newProctorLiveHub()
	initChunk := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x01}
	nextChunk := []byte{0x02, 0x03, 0x04}
	h.publish(7, initChunk, true)

	initial, ch, cancel := h.subscribe(7)
	defer cancel()
	if len(initial) != 1 || !bytes.Equal(initial[0], initChunk) {
		t.Fatalf("initial chunks = %q, want init only", initial)
	}
	h.publish(7, nextChunk, false)
	select {
	case got := <-ch:
		if !bytes.Equal(got, nextChunk) {
			t.Fatalf("broadcast chunk = %q, want %q", got, nextChunk)
		}
	case <-time.After(time.Second):
		t.Fatal("broadcast chunk not delivered")
	}

	// A second viewer joining later gets the init segment and the recent cluster.
	initial2, ch2, cancel2 := h.subscribe(7)
	defer cancel2()
	if len(initial2) != 2 || !bytes.Equal(initial2[0], initChunk) || !bytes.Equal(initial2[1], nextChunk) {
		t.Fatalf("late subscriber initial = %q", initial2)
	}
	h.closeVideo(7)
	if _, ok := <-ch; ok {
		t.Fatal("viewer channel was not closed when the recording ended")
	}
	if _, ok := <-ch2; ok {
		t.Fatal("late viewer channel was not closed when the recording ended")
	}
	// Cancelling after close must not close a channel twice.
	cancel()
	cancel2()
}

func TestProctorQualityPerContestIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{ProctoringDir: t.TempDir()}
	ctx := context.Background()
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Email: prefix + "-admin@example.test", Role: RoleAdmin}
	participantID := insertVariantUser(t, ctx, pool, prefix+"-student@example.test", RoleParticipant, "Студент")
	participant := &User{ID: participantID, Email: prefix + "-student@example.test", Role: RoleParticipant}

	now := time.Now().UTC()
	base := map[string]any{
		"kind": "olympiad", "title": prefix + "-quality", "description": "",
		"startsAt": now.Add(-time.Hour).Format(time.RFC3339), "endsAt": now.Add(time.Hour).Format(time.RFC3339),
		"isPublished": true, "proctoringEnabled": true, "proctoringMode": "live", "proctoringIntervalSec": 25,
		"proctoringQuality": "low",
	}
	rec := invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, base))
	if rec.Code != http.StatusOK {
		t.Fatalf("save contest with quality: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("created contest: %v, body %s", err, rec.Body.String())
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1", created.ID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2)", adminID, participantID)
	})
	contestID := strconv.FormatInt(created.ID, 10)

	bad := map[string]any{}
	for k, v := range base {
		bad[k] = v
	}
	bad["proctoringQuality"] = "ultra"
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, bad))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_proctor_video_quality" {
		t.Fatalf("invalid contest quality: status %d, body %s", rec.Code, rec.Body.String())
	}

	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost,
		fmt.Sprintf("/api/contests/%d/proctor/start", created.ID),
		jsonBody(t, map[string]any{"consent": true}), "id", contestID)
	if rec.Code != http.StatusOK {
		t.Fatalf("start live proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	var started struct {
		Mode  string             `json:"mode"`
		Video proctorVideoPreset `json:"video"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.Mode != "live" || started.Video.Key != "low" || started.Video.Bitrate != 80_000 {
		t.Fatalf("started = %+v, err = %v, body = %s", started, err, rec.Body.String())
	}

	// Sequenced chunks: duplicate retries are acknowledged without appending twice.
	rec = invokeHandler(s.handleProctorVideoCreate, participant, http.MethodPost, "/api/contests/x/proctor/videos",
		jsonBody(t, map[string]any{"mime": "video/webm;codecs=vp8"}), "id", contestID)
	if rec.Code != http.StatusOK {
		t.Fatalf("create live video: status %d, body %s", rec.Code, rec.Body.String())
	}
	var video struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &video); err != nil || video.ID == 0 {
		t.Fatalf("created video: %v, body %s", err, rec.Body.String())
	}
	videoID := strconv.FormatInt(video.ID, 10)
	upload := func(seq string, data []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost,
			fmt.Sprintf("/api/contests/%d/proctor/videos/%d/chunk", created.ID, video.ID), bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/octet-stream")
		if seq != "" {
			req.Header.Set("X-Chunk-Seq", seq)
		}
		req.SetPathValue("id", contestID)
		req.SetPathValue("videoId", videoID)
		out := httptest.NewRecorder()
		s.handleProctorVideoChunk(out, req, participant)
		return out
	}
	first := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x01}
	second := []byte{0x02, 0x03, 0x04}
	if rec := upload("0", first); rec.Code != http.StatusOK {
		t.Fatalf("chunk 0: status %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := upload("0", first); rec.Code != http.StatusOK {
		t.Fatalf("duplicate chunk 0: status %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := upload("2", second); rec.Code != http.StatusConflict || responseError(t, rec) != "chunk_out_of_order" {
		t.Fatalf("chunk 2 before 1: status %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := upload("1", second); rec.Code != http.StatusOK {
		t.Fatalf("chunk 1: status %d, body %s", rec.Code, rec.Body.String())
	}
	var bytesStored int64
	if err := pool.QueryRow(ctx, "SELECT bytes FROM proctor_videos WHERE id = $1", video.ID).Scan(&bytesStored); err != nil {
		t.Fatal(err)
	}
	if bytesStored != int64(len(first)+len(second)) {
		t.Fatalf("stored bytes = %d, want %d", bytesStored, len(first)+len(second))
	}
}

package server

import (
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// proctorLiveHub fans out WebM chunks of live recordings to staff players.
// The recording is still written to disk: the hub only saves the participants
// from re-reading the growing file.
type proctorLiveHub struct {
	mu      sync.Mutex
	streams map[int64]*proctorLiveStream
}

type proctorLiveStream struct {
	init   []byte
	recent [][]byte
	subs   map[chan []byte]struct{}
}

func newProctorLiveHub() *proctorLiveHub {
	return &proctorLiveHub{streams: map[int64]*proctorLiveStream{}}
}

func (s *Server) liveHub() *proctorLiveHub {
	s.proctorLiveOnce.Do(func() {
		s.proctorLive = newProctorLiveHub()
	})
	return s.proctorLive
}

func (h *proctorLiveHub) publish(videoID int64, data []byte, first bool) {
	chunk := append([]byte(nil), data...)
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.streams[videoID]
	if st == nil {
		st = &proctorLiveStream{subs: map[chan []byte]struct{}{}}
		h.streams[videoID] = st
	}
	if first && len(st.init) == 0 {
		st.init = chunk
	} else {
		st.recent = append(st.recent, chunk)
		if len(st.recent) > 2 {
			st.recent = st.recent[len(st.recent)-2:]
		}
	}
	for ch := range st.subs {
		select {
		case ch <- chunk:
		default:
			// A slow viewer must reconnect rather than miss a chunk and corrupt
			// the MSE stream.
			delete(st.subs, ch)
			close(ch)
		}
	}
}

func (h *proctorLiveHub) subscribe(videoID int64) (initial [][]byte, ch chan []byte, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.streams[videoID]
	if st == nil {
		st = &proctorLiveStream{subs: map[chan []byte]struct{}{}}
		h.streams[videoID] = st
	}
	if len(st.init) > 0 {
		initial = append(initial, append([]byte(nil), st.init...))
	}
	for _, c := range st.recent {
		initial = append(initial, append([]byte(nil), c...))
	}
	ch = make(chan []byte, 256)
	st.subs[ch] = struct{}{}
	cancel = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if cur := h.streams[videoID]; cur != nil {
			if _, ok := cur.subs[ch]; ok {
				delete(cur.subs, ch)
				close(ch)
			}
		}
	}
	return initial, ch, cancel
}

func (h *proctorLiveHub) seed(videoID int64, data []byte) {
	if len(data) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.streams[videoID]
	if st == nil {
		st = &proctorLiveStream{subs: map[chan []byte]struct{}{}}
		h.streams[videoID] = st
	}
	if len(st.init) == 0 {
		st.init = append([]byte(nil), data...)
	}
}

func (h *proctorLiveHub) closeVideo(videoID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if st := h.streams[videoID]; st != nil {
		delete(h.streams, videoID)
		for ch := range st.subs {
			delete(st.subs, ch)
			close(ch)
		}
	}
}

func (h *proctorLiveHub) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, st := range h.streams {
		delete(h.streams, id)
		for ch := range st.subs {
			delete(st.subs, ch)
			close(ch)
		}
	}
}

// handleProctorVideoLive streams an active live recording to a staff MSE
// player. It starts with the WebM initialization segment, optionally sends
// the last few clusters for an immediate picture, and then pushes each newly
// uploaded chunk without polling the growing file.
func (s *Server) handleProctorVideoLive(w http.ResponseWriter, r *http.Request, _ *User) {
	videoID := pathID(r, "id")
	var rel string
	var endedAt *time.Time
	var mode string
	err := s.db.QueryRow(r.Context(),
		`SELECT pv.path, pv.ended_at, c.proctoring_mode
		 FROM proctor_videos pv JOIN contests c ON c.id = pv.contest_id
		 WHERE pv.id = $1`, videoID).Scan(&rel, &endedAt, &mode)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if mode != "video" && mode != "live" {
		fail(w, http.StatusConflict, "not_live")
		return
	}
	if endedAt != nil {
		fail(w, http.StatusConflict, "video_finished")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		internal(w, r, errors.New("streaming unsupported"))
		return
	}

	initial, ch, cancel := s.liveHub().subscribe(videoID)
	defer cancel()

	// After a server restart the in-memory hub has no initialization segment:
	// read a snapshot of the file once, then continue with new chunks.
	if len(initial) == 0 && rel != "" {
		if full, ok := s.proctorFullPath(rel); ok {
			if data, readErr := os.ReadFile(full); readErr == nil && len(data) > 0 {
				initial = [][]byte{data}
				s.liveHub().seed(videoID, data)
			}
		}
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for _, part := range initial {
		if _, err := w.Write(part); err != nil {
			return
		}
		flusher.Flush()
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case part, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(part); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

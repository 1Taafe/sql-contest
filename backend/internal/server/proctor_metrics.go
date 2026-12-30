package server

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type proctorFFmpegFailure struct {
	At        time.Time `json:"at"`
	Operation string    `json:"operation"`
	VideoID   int64     `json:"videoId,omitempty"`
	Message   string    `json:"message"`
}

func (s *Server) queueProctorFinalize(sessionID int64) {
	s.proctorJobsPending.Add(1)
	go func() {
		s.proctorJobsPending.Add(-1)
		s.proctorJobsRunning.Add(1)
		defer s.proctorJobsRunning.Add(-1)
		s.finalizeProctorSessionVideos(sessionID)
	}()
}

func (s *Server) recordProctorFFmpegFailure(operation string, videoID int64, err error, output string) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if out := strings.TrimSpace(output); out != "" {
		if msg != "" {
			msg += ": "
		}
		msg += out
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if msg == "" {
		msg = "ffmpeg failed"
	}
	s.proctorFFmpegErrors.Add(1)
	s.proctorFFmpegMu.Lock()
	s.proctorFFmpegLast = proctorFFmpegFailure{At: time.Now(), Operation: operation, VideoID: videoID, Message: msg}
	s.proctorFFmpegMu.Unlock()
}

func (s *Server) proctorDiskUsage() map[string]any {
	root := s.proctorRoot()
	var st unix.Statfs_t
	if err := unix.Statfs(root, &st); err != nil {
		return map[string]any{"error": err.Error()}
	}
	bsize := uint64(st.Bsize)
	total := uint64(st.Blocks) * bsize
	free := uint64(st.Bavail) * bsize
	used := uint64(0)
	if total >= free {
		used = total - free
	}
	return map[string]any{
		"totalBytes": total,
		"freeBytes":  free,
		"usedBytes":  used,
	}
}

type deployMetrics struct {
	DeployedAt    string  `json:"deployedAt"`
	BuildSeconds  float64 `json:"buildSeconds"`
	DeploySeconds float64 `json:"deploySeconds"`
	Commit        string  `json:"commit,omitempty"`
}

func (s *Server) proctorDeployState() map[string]any {
	started := s.startedAt
	if started.IsZero() {
		started = time.Now()
	}
	out := map[string]any{
		"startedAt": started,
		"uptimeSec": time.Since(started).Seconds(),
	}
	if s.cfg != nil && strings.TrimSpace(s.cfg.DeployMetricsFile) != "" {
		if raw, err := os.ReadFile(s.cfg.DeployMetricsFile); err == nil {
			var m deployMetrics
			if json.Unmarshal(raw, &m) == nil {
				if m.DeployedAt != "" {
					out["deployedAt"] = m.DeployedAt
				}
				out["buildSeconds"] = m.BuildSeconds
				out["deploySeconds"] = m.DeploySeconds
				if m.Commit != "" {
					out["commit"] = m.Commit
				}
			}
		}
	}
	return out
}

func (s *Server) proctorMetrics(ctx context.Context) map[string]any {
	var activeSessions, pendingChunks, pendingSessions int
	if err := s.db.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE ended_at IS NULL AND last_seen_at > now() - ($1 * interval '1 second')),
		        COALESCE(sum(pending_chunks) FILTER (WHERE ended_at IS NULL AND pending_chunks > 0), 0),
		        count(*) FILTER (WHERE ended_at IS NULL AND pending_chunks > 0)
		 FROM proctor_sessions`, int(proctorStaleAfter.Seconds())).Scan(&activeSessions, &pendingChunks, &pendingSessions); err != nil {
		// Do not hide the whole status page because of one metric query.
		activeSessions, pendingChunks, pendingSessions = 0, 0, 0
	}
	ffmpeg := map[string]any{"errors": s.proctorFFmpegErrors.Load()}
	s.proctorFFmpegMu.Lock()
	last := s.proctorFFmpegLast
	hasLast := !last.At.IsZero()
	s.proctorFFmpegMu.Unlock()
	if hasLast {
		ffmpeg["lastError"] = last
	}
	return map[string]any{
		"activeSessions":  activeSessions,
		"pendingChunks":   pendingChunks,
		"pendingSessions": pendingSessions,
		"mergePending":    s.proctorJobsPending.Load(),
		"mergeRunning":    s.proctorJobsRunning.Load(),
		"ffmpeg":          ffmpeg,
		"storage":         s.proctorDiskUsage(),
		"deploy":          s.proctorDeployState(),
	}
}

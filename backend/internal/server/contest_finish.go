package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// participationFinished reports whether the participant has finished the
// contest early. Such completion blocks all further task work.
func (s *Server) participationFinished(ctx context.Context, contestID, userID int64) (bool, error) {
	var finished bool
	err := s.db.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM contest_finishes WHERE contest_id = $1 AND user_id = $2)",
		contestID, userID).Scan(&finished)
	return finished, err
}

// handleContestFinish closes the participant's work irrevocably and ends the
// active screen capture session quietly: no alert event and no stop counter.
func (s *Server) handleContestFinish(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	ctx := r.Context()
	c, err := s.loadProctorContest(ctx, pathID(r, "id"))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Published) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	now := time.Now()
	if now.Before(c.StartsAt) {
		fail(w, http.StatusForbidden, "contest_not_started")
		return
	}
	if now.After(c.EndsAt) {
		fail(w, http.StatusForbidden, "contest_finished")
		return
	}
	blocked, err := s.participationBlocked(ctx, c.ID, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if blocked {
		fail(w, http.StatusForbidden, "participation_blocked")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx,
		`INSERT INTO contest_finishes (contest_id, user_id) VALUES ($1, $2)
		 ON CONFLICT (contest_id, user_id) DO NOTHING`, c.ID, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	// End the active capture session without recording `screen_stopped`: this
	// must not raise an organizer alert or increase the stop counter.
	var sessionID int64
	err = tx.QueryRow(ctx,
		`UPDATE proctor_sessions SET ended_at = now(), pending_chunks = 0
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL RETURNING id`,
		c.ID, u.ID).Scan(&sessionID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		internal(w, r, err)
		return
	}
	if err == nil {
		if _, err := tx.Exec(ctx,
			`INSERT INTO proctor_events (session_id, contest_id, user_id, kind, detail)
			 VALUES ($1, $2, $3, 'session_ended', 'participant_finished')`,
			sessionID, c.ID, u.ID); err != nil {
			internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "finished": true})
}

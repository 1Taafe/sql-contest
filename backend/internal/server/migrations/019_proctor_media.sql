-- A live proctor session opens tasks only after valid screen media arrives.
-- A consent flag and heartbeats alone do not prove that screen capture runs.
ALTER TABLE proctor_sessions
    ADD COLUMN media_at TIMESTAMPTZ;

-- Keep already-verified active sessions working across the deploy: derive the
-- last media timestamp from snapshots and uploaded video chunks.
UPDATE proctor_sessions ps
SET media_at = GREATEST(
    COALESCE((SELECT max(sn.created_at) FROM proctor_snapshots sn WHERE sn.session_id = ps.id), 'epoch'::timestamptz),
    COALESCE((SELECT max(COALESCE(pv.ended_at, pv.started_at)) FROM proctor_videos pv WHERE pv.session_id = ps.id AND pv.bytes > 0), 'epoch'::timestamptz)
)
WHERE EXISTS (SELECT 1 FROM proctor_snapshots sn WHERE sn.session_id = ps.id)
   OR EXISTS (SELECT 1 FROM proctor_videos pv WHERE pv.session_id = ps.id AND pv.bytes > 0);

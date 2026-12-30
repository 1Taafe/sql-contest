import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, type ProctorMode, type ProctorVideoPreset } from './api'
import {
  enqueueProctorChunk, enqueueProctorFinish, flushProctorQueue, proctorPendingChunksCount,
  proctorQueueHasChunks, subscribeProctorQueue,
} from './proctorQueue'

export type ProctorPhase = 'gate' | 'requesting' | 'active'

interface Recording {
  contestId: number
  videoId: number
  recorder: MediaRecorder
  stream: MediaStream
  canvas: HTMLCanvasElement
  drawTimer: number
  startedAt: number
  width: number
  height: number
  mime: string
  persist: Promise<void>
  chunkSeq: number
  closing: boolean
  finished: boolean
  keepalive: boolean
}

interface StartResponse {
  sessionId: number
  mode?: ProctorMode
  video?: ProctorVideoPreset
}

export interface ProctorController {
  phase: ProctorPhase
  active: boolean
  /** Shown to the participant after the browser sharing was stopped. */
  stoppedWarning: boolean
  errorCode: string | null
  start: () => void
  /** Stops the local capture after the participant finished the contest, without a proctor alert. */
  finish: () => void
}

/** Some browsers (notably Firefox) do not report which display surface was chosen. */
function browserReportsDisplaySurface(): boolean {
  try {
    const supported = navigator.mediaDevices?.getSupportedConstraints?.() as
      | (MediaTrackSupportedConstraints & { displaySurface?: boolean })
      | undefined
    return !!supported?.displaySurface
  } catch {
    return false
  }
}

/** Only the whole screen is accepted; a window or a browser tab is not. */
function displaysWholeScreen(track: MediaStreamTrack | undefined): boolean {
  if (!track) return false
  try {
    const settings = track.getSettings() as MediaTrackSettings & { displaySurface?: string }
    if (settings.displaySurface) return settings.displaySurface === 'monitor'
    // Firefox has no displaySurface constraint/setting at all: rejecting an
    // empty value would reject every screen share. The picker still asks the
    // participant to choose the entire screen (see ProctorGate).
    return !browserReportsDisplaySurface()
  } catch {
    return false
  }
}

/**
 * A live, unmuted, enabled video track. Safari pauses screen sharing by
 * muting the track (without ending it), so a paused share must be treated as
 * interrupted just like stopping it.
 */
function trackIsActive(track: MediaStreamTrack | undefined): boolean {
  return !!track && track.readyState === 'live' && !track.muted && track.enabled !== false
}

/** A frozen capture must not keep the session alive indefinitely. */
const FRAME_STALL_MS = 8000

/** Number of video frames decoded or presented so far, across browsers. */
function videoFrameCount(video: HTMLVideoElement): number {
  const legacy = video as HTMLVideoElement & { webkitDecodedFrameCount?: number }
  const total = typeof video.getVideoPlaybackQuality === 'function' ? video.getVideoPlaybackQuality().totalVideoFrames : 0
  return Math.max(total, legacy.webkitDecodedFrameCount ?? 0)
}

/**
 * Runs screen capture for one contest: asks the browser for a screen, opens a
 * proctor session on the server, keeps it alive and uploads compressed
 * snapshots. The server independently refuses tasks and submissions unless a
 * fresh session exists, so this hook also makes sure the capture really runs
 * on this page rather than relying on a stale session after a reload.
 */
export function useProctorCapture(
  contestId: number,
  enabled: boolean,
  intervalSec: number,
  mode: ProctorMode = 'snapshots',
): ProctorController {
  const [phase, setPhase] = useState<ProctorPhase>('gate')
  const [stoppedWarning, setStoppedWarning] = useState(false)
  const [errorCode, setErrorCode] = useState<string | null>(null)

  const streamRef = useRef<MediaStream | null>(null)
  const videoRef = useRef<HTMLVideoElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const frameCanvasRef = useRef<HTMLCanvasElement | null>(null)
  const recordingRef = useRef<Recording | null>(null)
  const sessionRef = useRef(false)
  const sessionContestRef = useRef(0)
  const busyRef = useRef(false)
  const snapshotBusyRef = useRef(false)
  const hbTimerRef = useRef<number | undefined>(undefined)
  const snapTimerRef = useRef<number | undefined>(undefined)
  const liveFrameTimerRef = useRef<number | undefined>(undefined)
  const firstSnapTimerRef = useRef<number | undefined>(undefined)
  const surfaceTimerRef = useRef<number | undefined>(undefined)
  const frameWatchTimerRef = useRef<number | undefined>(undefined)
  const contestIdRef = useRef(contestId)
  const enabledRef = useRef(enabled)
  const intervalRef = useRef(intervalSec)
  const modeRef = useRef<ProctorMode>(mode)

  contestIdRef.current = contestId
  enabledRef.current = enabled
  intervalRef.current = intervalSec
  modeRef.current = mode

  const clearTimers = () => {
    if (hbTimerRef.current !== undefined) window.clearInterval(hbTimerRef.current)
    if (snapTimerRef.current !== undefined) window.clearInterval(snapTimerRef.current)
    if (liveFrameTimerRef.current !== undefined) window.clearInterval(liveFrameTimerRef.current)
    if (firstSnapTimerRef.current !== undefined) window.clearTimeout(firstSnapTimerRef.current)
    if (surfaceTimerRef.current !== undefined) window.clearInterval(surfaceTimerRef.current)
    if (frameWatchTimerRef.current !== undefined) window.clearInterval(frameWatchTimerRef.current)
    hbTimerRef.current = undefined
    snapTimerRef.current = undefined
    liveFrameTimerRef.current = undefined
    firstSnapTimerRef.current = undefined
    surfaceTimerRef.current = undefined
    frameWatchTimerRef.current = undefined
  }

  const finishVideo = async (rec: Recording, keepalive = false) => {
    if (rec.finished) return
    rec.finished = true
    const durationMs = Math.max(0, Date.now() - rec.startedAt)
    const payload = { durationMs, width: rec.width, height: rec.height, mime: rec.mime }
    try {
      await rec.persist
    } catch {
      // IndexedDB unavailability must not stop the final upload attempt.
    }
    // The finish request is queued only after all chunks are safe: the server
    // refuses chunks of an already finished recording.
    if (keepalive && !proctorQueueHasChunks(rec.contestId, rec.videoId)) {
      try {
        void fetch(`/api/contests/${rec.contestId}/proctor/videos/${rec.videoId}/finish`, {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
          keepalive: true,
        }).catch(() => {})
      } catch {
        // the page may already be unloading
      }
    }
    try {
      await enqueueProctorFinish(rec.contestId, rec.videoId, payload)
      if (!keepalive) await flushProctorQueue()
    } catch {
      // The persistent queue will retry the finish when storage/network recovers.
    }
  }

  const stopRecording = (keepalive = false) => {
    const rec = recordingRef.current
    if (!rec) return
    recordingRef.current = null
    window.clearInterval(rec.drawTimer)
    rec.keepalive = keepalive
    if (rec.recorder.state !== 'inactive') {
      rec.closing = true
      try {
        rec.recorder.stop()
      } catch {
        for (const track of rec.stream.getTracks()) {
          try {
            track.stop()
          } catch {
            // ignore
          }
        }
        void finishVideo(rec, keepalive)
      }
      if (keepalive) {
        for (const track of rec.stream.getTracks()) {
          try {
            track.stop()
          } catch {
            // ignore
          }
        }
      }
    } else {
      for (const track of rec.stream.getTracks()) {
        try {
          track.stop()
        } catch {
          // ignore
        }
      }
      void finishVideo(rec, keepalive)
    }
  }

  const endStream = useCallback((reason: string, keepalive = false, notifyServer = true) => {
    const stream = streamRef.current
    const video = videoRef.current
    const id = sessionContestRef.current
    const hadSession = sessionRef.current
    stopRecording(keepalive)
    clearTimers()
    streamRef.current = null
    videoRef.current = null
    sessionRef.current = false
    sessionContestRef.current = 0
    busyRef.current = false
    snapshotBusyRef.current = false
    if (video) {
      video.pause()
      video.srcObject = null
      video.remove()
    }
    if (stream) {
      for (const track of stream.getTracks()) {
        track.onended = null
        track.stop()
      }
    }
    if (notifyServer && hadSession && id > 0) {
      try {
        void fetch(`/api/contests/${id}/proctor/stop`, {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ reason }),
          keepalive,
        }).catch(() => {})
      } catch {
        // the page may already be unloading
      }
    }
  }, [])

  const finish = useCallback(() => {
    // The server already closed the proctor session quietly in /finish, so do
    // not send /proctor/stop (that would look like a participant stop event).
    endStream('participant_finished', false, false)
    setStoppedWarning(false)
    setErrorCode(null)
    setPhase('gate')
  }, [endStream])

  /** Only a live, unmuted, whole-screen capture is allowed. */
  const enforceFullScreen = useCallback((): boolean => {
    const stream = streamRef.current
    if (!stream) return false
    const track = stream.getVideoTracks()[0]
    if (trackIsActive(track) && displaysWholeScreen(track)) return true
    endStream(track && !trackIsActive(track) ? 'screen_stopped' : 'wrong_surface')
    setStoppedWarning(true)
    setPhase('gate')
    return false
  }, [endStream])

  const restartSession = useCallback(async (): Promise<boolean> => {
    const id = contestIdRef.current
    if (!id || !streamRef.current) return false
    try {
      await api<StartResponse>('POST', `/contests/${id}/proctor/start`, { consent: true })
      sessionRef.current = true
      setErrorCode(null)
      return true
    } catch (e) {
      if (e instanceof ApiError) {
        if (e.code === 'contest_finished' || e.code === 'proctoring_disabled' || e.code === 'not_found') {
          endStream('contest_finished')
          setPhase('gate')
        } else {
          setErrorCode(e.code)
        }
      } else {
        setErrorCode('network')
      }
      return false
    }
  }, [endStream])

  const sendHeartbeat = useCallback(async () => {
    if (!sessionRef.current || !streamRef.current) return
    if (!enforceFullScreen()) return
    const id = contestIdRef.current
    try {
      await api('POST', `/contests/${id}/proctor/heartbeat`, { pendingChunks: proctorPendingChunksCount() })
      setErrorCode((prev) => (prev === 'network' ? null : prev))
    } catch (e) {
      if (e instanceof ApiError) {
        if (e.code === 'proctor_inactive') {
          await restartSession()
        } else if (e.code === 'contest_finished' || e.code === 'proctoring_disabled' || e.code === 'not_found') {
          endStream('contest_finished')
          setPhase('gate')
        } else if (e.code !== 'rate_limited') {
          setErrorCode(e.code)
        }
      } else {
        setErrorCode('network')
      }
    }
  }, [enforceFullScreen, endStream, restartSession])

  const takeSnapshot = useCallback(async () => {
    if (!sessionRef.current || snapshotBusyRef.current) return
    if (!enforceFullScreen()) return
    const video = videoRef.current
    if (!video || video.readyState < 2 || video.videoWidth === 0 || video.videoHeight === 0) return
    const id = contestIdRef.current
    const scale = Math.min(1, 1280 / Math.max(video.videoWidth, video.videoHeight))
    const width = Math.max(1, Math.round(video.videoWidth * scale))
    const height = Math.max(1, Math.round(video.videoHeight * scale))
    let canvas = canvasRef.current
    if (!canvas) {
      canvas = document.createElement('canvas')
      canvasRef.current = canvas
    }
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    let image: string
    try {
      ctx.drawImage(video, 0, 0, width, height)
      image = canvas.toDataURL('image/jpeg', 0.8)
    } catch {
      setErrorCode('proctor_capture_failed')
      return
    }
    snapshotBusyRef.current = true
    try {
      await api('POST', `/contests/${id}/proctor/snapshots`, { image })
      setErrorCode(null)
    } catch (e) {
      if (e instanceof ApiError) {
        if (e.code === 'proctor_inactive') {
          await restartSession()
        } else if (e.code === 'contest_finished' || e.code === 'proctoring_disabled' || e.code === 'not_found') {
          endStream('contest_finished')
          setPhase('gate')
        } else if (e.code !== 'rate_limited') {
          setErrorCode(e.code)
        }
      } else {
        setErrorCode('network')
      }
    } finally {
      snapshotBusyRef.current = false
    }
  }, [enforceFullScreen, endStream, restartSession])

  const takeLiveFrame = useCallback(async () => {
    if (!sessionRef.current || !streamRef.current) return
    if (!enforceFullScreen()) return
    const video = videoRef.current
    if (!video || video.readyState < 2 || video.videoWidth === 0 || video.videoHeight === 0) return
    const scale = Math.min(1, 640 / Math.max(video.videoWidth, video.videoHeight))
    const width = Math.max(1, Math.round(video.videoWidth * scale))
    const height = Math.max(1, Math.round(video.videoHeight * scale))
    let canvas = frameCanvasRef.current
    if (!canvas) {
      canvas = document.createElement('canvas')
      frameCanvasRef.current = canvas
    }
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    let image: string
    try {
      ctx.drawImage(video, 0, 0, width, height)
      image = canvas.toDataURL('image/jpeg', 0.65)
    } catch {
      return
    }
    try {
      await api('POST', `/contests/${contestIdRef.current}/proctor/frame`, { image })
    } catch (e) {
      if (e instanceof ApiError) {
        if (e.code === 'proctor_inactive') {
          await restartSession()
        } else if (e.code === 'contest_finished' || e.code === 'proctoring_disabled' || e.code === 'not_found') {
          endStream('contest_finished')
          setPhase('gate')
        }
      }
    }
  }, [enforceFullScreen, endStream, restartSession])

  const start = useCallback(() => {
    if (!enabledRef.current || busyRef.current || sessionRef.current) return
    if (!navigator.mediaDevices?.getDisplayMedia) {
      setErrorCode('proctor_unsupported')
      return
    }
    if (modeRef.current !== 'snapshots' && (typeof MediaRecorder === 'undefined' || typeof HTMLCanvasElement.prototype.captureStream !== 'function')) {
      setErrorCode('proctor_unsupported')
      return
    }
    busyRef.current = true
    setPhase('requesting')
    setErrorCode(null)
    void (async () => {
      let stream: MediaStream | null = null
      let activated = false
      try {
        try {
          // Must be called directly from the click: the browser needs a user gesture.
          const supported = (navigator.mediaDevices.getSupportedConstraints?.() ?? {}) as MediaTrackSupportedConstraints & {
            displaySurface?: boolean
            selfBrowserSurface?: boolean
            surfaceSwitching?: boolean
            monitorTypeSurfaces?: boolean
          }
          const videoConstraints: MediaTrackConstraints & { displaySurface?: 'monitor' } = {
            frameRate: { ideal: 5, max: 10 },
          }
          if (supported.displaySurface) videoConstraints.displaySurface = 'monitor'
          const constraints: DisplayMediaStreamOptions & {
            selfBrowserSurface?: 'include' | 'exclude'
            surfaceSwitching?: 'include' | 'exclude'
            monitorTypeSurfaces?: 'include' | 'exclude'
          } = { video: videoConstraints, audio: false }
          if (supported.selfBrowserSurface) constraints.selfBrowserSurface = 'exclude'
          if (supported.surfaceSwitching) constraints.surfaceSwitching = 'exclude'
          if (supported.monitorTypeSurfaces) constraints.monitorTypeSurfaces = 'include'
          stream = await navigator.mediaDevices.getDisplayMedia(constraints)
        } catch (e) {
          const name = e instanceof DOMException ? e.name : ''
          if (name === 'NotAllowedError' || name === 'AbortError') setErrorCode('proctor_permission_denied')
          else if (name === 'NotSupportedError') setErrorCode('proctor_unsupported')
          else setErrorCode('proctor_capture_failed')
          return
        }
        const track = stream.getVideoTracks()[0]
        // Selecting a window or a tab must just show an error and leave the page as it is.
        if (!displaysWholeScreen(track)) {
          stream.getTracks().forEach((t) => t.stop())
          stream = null
          setErrorCode('proctor_fullscreen_required')
          return
        }
        if (!enabledRef.current) {
          stream.getTracks().forEach((t) => t.stop())
          stream = null
          return
        }
        const id = contestIdRef.current
        let started: StartResponse
        try {
          started = await api<StartResponse>('POST', `/contests/${id}/proctor/start`, { consent: true })
        } catch (e) {
          stream.getTracks().forEach((t) => t.stop())
          stream = null
          setErrorCode(e instanceof ApiError ? e.code : 'proctor_capture_failed')
          return
        }
        // If the contest ended while the browser prompt was open, close the session quietly.
        if (!enabledRef.current) {
          streamRef.current = stream
          sessionRef.current = true
          sessionContestRef.current = id
          stream = null
          endStream('contest_finished')
          return
        }

        streamRef.current = stream
        sessionContestRef.current = id
        sessionRef.current = true
        stream = null // owned by streamRef from here
        setStoppedWarning(false)

        const video = document.createElement('video')
        video.muted = true
        video.playsInline = true
        video.autoplay = true
        video.setAttribute('aria-hidden', 'true')
        video.style.cssText = 'position:fixed;left:-10px;top:-10px;width:1px;height:1px;opacity:0;pointer-events:none'
        video.srcObject = streamRef.current
        document.body.appendChild(video)
        videoRef.current = video
        void video.play().catch(() => setErrorCode('proctor_capture_failed'))

        const activeStream = streamRef.current
        const stopSharing = (reason: string) => {
          if (streamRef.current !== activeStream) return
          endStream(reason)
          setStoppedWarning(true)
          setPhase('gate')
        }
        track.onended = () => stopSharing('screen_stopped')
        track.addEventListener('mute', () => stopSharing('screen_stopped'))
        track.addEventListener('configurationchange', () => {
          if (streamRef.current !== activeStream) return
          if (!displaysWholeScreen(track)) stopSharing('wrong_surface')
        })
        if (!trackIsActive(track) || !displaysWholeScreen(track)) {
          stopSharing(trackIsActive(track) ? 'wrong_surface' : 'screen_stopped')
          return
        }
        // A live track can still stop delivering frames (for example a frozen
        // capture). Watch both presented-frame callbacks and decoded counters.
        let lastFrameAt = Date.now()
        let lastFrameCount = videoFrameCount(video)
        const onFrame = () => {
          if (streamRef.current !== activeStream) return
          lastFrameAt = Date.now()
          if (typeof video.requestVideoFrameCallback === 'function') video.requestVideoFrameCallback(onFrame)
        }
        if (typeof video.requestVideoFrameCallback === 'function') video.requestVideoFrameCallback(onFrame)
        frameWatchTimerRef.current = window.setInterval(() => {
          if (streamRef.current !== activeStream) return
          if (document.visibilityState !== 'visible') {
            lastFrameAt = Date.now()
            lastFrameCount = videoFrameCount(video)
            return
          }
          const count = videoFrameCount(video)
          if (count > lastFrameCount) {
            lastFrameCount = count
            lastFrameAt = Date.now()
            return
          }
          if (Date.now() - lastFrameAt >= FRAME_STALL_MS) stopSharing('screen_stopped')
        }, 1000)

        const activeMode: ProctorMode = started.mode === 'video' ? 'video' : started.mode === 'live' ? 'live' : 'snapshots'
        if (activeMode === 'video' || activeMode === 'live') {
          const config = started.video ?? { key: 'standard', width: 854, height: 480, fps: 4, bitrate: 150_000 }
          const canvas = document.createElement('canvas')
          canvas.width = config.width
          canvas.height = config.height
          const ctx = canvas.getContext('2d')
          if (!ctx) throw new ApiError(0, 'proctor_capture_failed')
          const mimeCandidates = activeMode === 'live'
            ? ['video/webm;codecs=vp8', 'video/webm;codecs=vp9', 'video/webm']
            : ['video/webm;codecs=vp9', 'video/webm;codecs=vp8', 'video/webm']
          const mime = mimeCandidates.find((candidate) => MediaRecorder.isTypeSupported(candidate)) ?? 'video/webm'
          const row = await api<{ id: number }>('POST', `/contests/${id}/proctor/videos`, {
            mime, width: config.width, height: config.height,
          })
          if (streamRef.current !== activeStream) return
          const draw = () => {
            const v = videoRef.current
            if (!v || v.readyState < 2 || v.videoWidth === 0 || v.videoHeight === 0) return
            const scale = Math.min(config.width / v.videoWidth, config.height / v.videoHeight)
            const dw = Math.max(1, Math.round(v.videoWidth * scale))
            const dh = Math.max(1, Math.round(v.videoHeight * scale))
            const dx = Math.round((config.width - dw) / 2)
            const dy = Math.round((config.height - dh) / 2)
            ctx.fillStyle = '#000'
            ctx.fillRect(0, 0, config.width, config.height)
            ctx.drawImage(v, dx, dy, dw, dh)
          }
          draw()
          const drawTimer = window.setInterval(draw, Math.max(100, Math.round(1000 / config.fps)))
          const canvasStream = canvas.captureStream(config.fps)
          const recorder = new MediaRecorder(canvasStream, {
            mimeType: mime,
            videoBitsPerSecond: config.bitrate,
          })
          const rec: Recording = {
            contestId: id,
            videoId: row.id,
            recorder,
            stream: canvasStream,
            canvas,
            drawTimer,
            startedAt: Date.now(),
            width: config.width,
            height: config.height,
            mime,
            persist: Promise.resolve(),
            chunkSeq: 0,
            closing: false,
            finished: false,
            keepalive: false,
          }
          recorder.ondataavailable = (event) => {
            if (!event.data || event.data.size === 0) return
            const blob = event.data
            const seq = rec.chunkSeq++
            rec.persist = rec.persist.then(() => enqueueProctorChunk(id, row.id, seq, blob)).catch(() => {
              setErrorCode('network')
            })
          }
          recorder.onerror = () => setErrorCode('proctor_capture_failed')
          recorder.onstop = () => {
            for (const track of rec.stream.getTracks()) {
              try {
                track.stop()
              } catch {
                // ignore
              }
            }
            void finishVideo(rec, rec.keepalive)
          }
          recordingRef.current = rec
          recorder.start(activeMode === 'live' ? 1_000 : 5_000)
        }

        activated = true
        setPhase('active')
        void sendHeartbeat()
        if (activeMode === 'video' || activeMode === 'live') {
          firstSnapTimerRef.current = window.setTimeout(() => {
            void takeLiveFrame()
          }, 1500)
          liveFrameTimerRef.current = window.setInterval(() => {
            void takeLiveFrame()
          }, 10_000)
        } else {
          firstSnapTimerRef.current = window.setTimeout(() => {
            void takeSnapshot()
          }, 1000)
          const snapMs = Math.max(5, intervalRef.current) * 1000
          snapTimerRef.current = window.setInterval(() => {
            void takeSnapshot()
          }, snapMs)
        }
        hbTimerRef.current = window.setInterval(() => {
          void sendHeartbeat()
        }, 15_000)
        surfaceTimerRef.current = window.setInterval(() => {
          enforceFullScreen()
        }, 1000)
      } catch (e) {
        if (streamRef.current) {
          endStream('proctor_capture_failed')
        } else if (stream) {
          stream.getTracks().forEach((t) => t.stop())
        }
        setErrorCode(e instanceof ApiError ? e.code : 'proctor_capture_failed')
      } finally {
        busyRef.current = false
        if (!activated) setPhase('gate')
      }
    })()
  }, [endStream, enforceFullScreen, restartSession, sendHeartbeat, takeLiveFrame, takeSnapshot])

  // A persistent upload failure must be visible next to the capture status.
  useEffect(() => subscribeProctorQueue((state) => {
    if (!sessionRef.current) return
    if (state.failing) setErrorCode('network')
    else setErrorCode((prev) => (prev === 'network' ? null : prev))
  }), [])

  // Close the stream when the contest stops needing it, the contest changes,
  // or the page is left.
  useEffect(() => {
    setPhase('gate')
    setStoppedWarning(false)
    setErrorCode(null)
    return () => {
      if (streamRef.current) endStream('page_left')
    }
  }, [enabled, contestId, endStream])

  // A reload or navigation away stops the browser stream: tell the server at
  // once with a keepalive request instead of waiting for the stale sweep.
  useEffect(() => {
    const onLeave = () => {
      if (streamRef.current) {
        endStream('page_left', true)
        setPhase('gate')
        setStoppedWarning(true)
      }
    }
    window.addEventListener('pagehide', onLeave)
    window.addEventListener('beforeunload', onLeave)
    return () => {
      window.removeEventListener('pagehide', onLeave)
      window.removeEventListener('beforeunload', onLeave)
    }
  }, [endStream])

  return {
    phase,
    active: enabled && phase === 'active' && sessionRef.current,
    stoppedWarning,
    errorCode,
    start,
    finish,
  }
}

/**
 * Persistent upload queue for proctoring video chunks.
 *
 * MediaRecorder produces chunks continuously while the screen is shared.
 * IndexedDB keeps every chunk until the server confirms it, and the queue
 * retries after a network outage or a reload instead of losing fragments.
 */

export interface ProctorFinishPayload {
  durationMs: number
  width: number
  height: number
  mime: string
}

interface QueuedChunk {
  id?: number
  contestId: number
  videoId: number
  seq: number
  blob: Blob
  createdAt: number
}

interface QueuedFinish {
  key: string
  contestId: number
  videoId: number
  payload: ProctorFinishPayload
  createdAt: number
}

export interface ProctorQueueState {
  pendingChunks: number
  failing: boolean
  lastError: string | null
}

const DB_NAME = 'sql-contest-proctor-queue'
const DB_VERSION = 1
const CHUNKS = 'chunks'
const FINISHES = 'finishes'
const MAX_RETRY_MS = 15_000

let dbPromise: Promise<IDBDatabase | null> | null = null
let memoryId = 0
let memoryChunks: QueuedChunk[] = []
let memoryFinishes: QueuedFinish[] = []
let pendingChunksCount = 0
const pendingFinishKeys = new Set<string>()
const pendingByVideo = new Map<string, number>()
let failing = false
let lastError: string | null = null
let retryDelay = 2000
let retryTimer: number | undefined
let flushing: Promise<void> | null = null
let rerun = false
const listeners = new Set<(state: ProctorQueueState) => void>()
let started = false
let hydrate: Promise<void> = Promise.resolve()

const videoKey = (contestId: number, videoId: number) => `${contestId}:${videoId}`

function openDB(): Promise<IDBDatabase | null> {
  if (dbPromise) return dbPromise
  dbPromise = new Promise((resolve) => {
    if (typeof indexedDB === 'undefined') {
      resolve(null)
      return
    }
    let req: IDBOpenDBRequest
    try {
      req = indexedDB.open(DB_NAME, DB_VERSION)
    } catch {
      resolve(null)
      return
    }
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(CHUNKS)) db.createObjectStore(CHUNKS, { keyPath: 'id', autoIncrement: true })
      if (!db.objectStoreNames.contains(FINISHES)) db.createObjectStore(FINISHES, { keyPath: 'key' })
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => resolve(null)
    req.onblocked = () => resolve(null)
  })
  return dbPromise
}

function idbRequest<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error ?? new Error('IndexedDB request failed'))
  })
}

function idbTransactionDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error ?? new Error('IndexedDB transaction failed'))
    tx.onabort = () => reject(tx.error ?? new Error('IndexedDB transaction aborted'))
  })
}

async function idbGetAll<T>(db: IDBDatabase, store: string): Promise<T[]> {
  const tx = db.transaction(store, 'readonly')
  return idbRequest(tx.objectStore(store).getAll()) as Promise<T[]>
}

async function addChunkRecord(record: QueuedChunk): Promise<void> {
  const db = await openDB()
  if (!db) {
    record.id = ++memoryId
    memoryChunks.push(record)
    return
  }
  try {
    const tx = db.transaction(CHUNKS, 'readwrite')
    const req = tx.objectStore(CHUNKS).add(record)
    record.id = (await idbRequest(req)) as number
    await idbTransactionDone(tx)
  } catch {
    record.id = ++memoryId
    memoryChunks.push(record)
  }
}

async function deleteChunkRecord(record: QueuedChunk): Promise<void> {
  const db = await openDB()
  if (db && record.id !== undefined) {
    try {
      const tx = db.transaction(CHUNKS, 'readwrite')
      tx.objectStore(CHUNKS).delete(record.id)
      await idbTransactionDone(tx)
      return
    } catch {
      // fall through to memory cleanup
    }
  }
  const idx = memoryChunks.findIndex((c) => c.id === record.id)
  if (idx >= 0) memoryChunks.splice(idx, 1)
}

async function putFinishRecord(record: QueuedFinish): Promise<void> {
  const db = await openDB()
  if (!db) {
    const idx = memoryFinishes.findIndex((f) => f.key === record.key)
    if (idx >= 0) memoryFinishes[idx] = record
    else memoryFinishes.push(record)
    return
  }
  try {
    const tx = db.transaction(FINISHES, 'readwrite')
    tx.objectStore(FINISHES).put(record)
    await idbTransactionDone(tx)
  } catch {
    const idx = memoryFinishes.findIndex((f) => f.key === record.key)
    if (idx >= 0) memoryFinishes[idx] = record
    else memoryFinishes.push(record)
  }
}

async function deleteFinishRecord(record: QueuedFinish): Promise<void> {
  const db = await openDB()
  if (db) {
    try {
      const tx = db.transaction(FINISHES, 'readwrite')
      tx.objectStore(FINISHES).delete(record.key)
      await idbTransactionDone(tx)
      return
    } catch {
      // fall through to memory cleanup
    }
  }
  const idx = memoryFinishes.findIndex((f) => f.key === record.key)
  if (idx >= 0) memoryFinishes.splice(idx, 1)
}

function snapshot(): ProctorQueueState {
  return { pendingChunks: pendingChunksCount, failing, lastError }
}

function emit() {
  const state = snapshot()
  for (const listener of listeners) listener(state)
}

function setFailing(message: string) {
  if (failing && lastError === message) return
  failing = true
  lastError = message
  emit()
}

function clearFailing() {
  if (!failing && lastError === null) return
  failing = false
  lastError = null
  emit()
}

export function subscribeProctorQueue(listener: (state: ProctorQueueState) => void): () => void {
  listeners.add(listener)
  listener(snapshot())
  return () => listeners.delete(listener)
}

export function proctorPendingChunksCount(): number {
  return pendingChunksCount
}

export function proctorQueueHasChunks(contestId: number, videoId: number): boolean {
  return (pendingByVideo.get(videoKey(contestId, videoId)) ?? 0) > 0
}

function incrementChunkCount(contestId: number, videoId: number, delta: number) {
  const key = videoKey(contestId, videoId)
  const next = Math.max(0, (pendingByVideo.get(key) ?? 0) + delta)
  if (next === 0) pendingByVideo.delete(key)
  else pendingByVideo.set(key, next)
  pendingChunksCount = Math.max(0, pendingChunksCount + delta)
  emit()
}

export async function enqueueProctorChunk(contestId: number, videoId: number, seq: number, blob: Blob): Promise<void> {
  if (!blob || blob.size === 0) return
  await hydrate
  const record: QueuedChunk = { contestId, videoId, seq, blob, createdAt: Date.now() }
  // Update the visible queue synchronously so a pagehide handler sees it.
  incrementChunkCount(contestId, videoId, 1)
  await addChunkRecord(record)
  scheduleProctorFlush(failing ? retryDelay : 0)
}

export async function enqueueProctorFinish(contestId: number, videoId: number, payload: ProctorFinishPayload): Promise<void> {
  await hydrate
  const key = videoKey(contestId, videoId)
  const record: QueuedFinish = { key, contestId, videoId, payload, createdAt: Date.now() }
  const isNew = !pendingFinishKeys.has(key)
  pendingFinishKeys.add(key)
  if (isNew) emit()
  await putFinishRecord(record)
  scheduleProctorFlush(failing ? retryDelay : 0)
}

async function uploadChunk(chunk: QueuedChunk): Promise<'ok' | 'retry' | 'drop'> {
  let res: Response
  try {
    res = await fetch(`/api/contests/${chunk.contestId}/proctor/videos/${chunk.videoId}/chunk`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/octet-stream', 'X-Chunk-Seq': String(chunk.seq) },
      body: chunk.blob,
    })
  } catch {
    setFailing('network')
    return 'retry'
  }
  if (res.ok) return 'ok'
  if (res.status === 401 || res.status === 408 || res.status === 429 || res.status >= 500) {
    setFailing(`http_${res.status}`)
    return 'retry'
  }
  if (res.status === 409) {
    // A different sequence position means an earlier fragment is gone; keeping
    // this chunk forever would block every later upload.
    setFailing('chunk_out_of_order')
    return 'drop'
  }
  return 'drop'
}

async function uploadFinish(finish: QueuedFinish): Promise<'ok' | 'retry' | 'drop'> {
  let res: Response
  try {
    res = await fetch(`/api/contests/${finish.contestId}/proctor/videos/${finish.videoId}/finish`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(finish.payload),
    })
  } catch {
    setFailing('network')
    return 'retry'
  }
  if (res.ok) return 'ok'
  if (res.status === 401 || res.status === 408 || res.status === 429 || res.status >= 500) {
    setFailing(`http_${res.status}`)
    return 'retry'
  }
  return 'drop'
}

function scheduleRetry() {
  if (retryTimer !== undefined) return
  const delay = retryDelay
  retryDelay = Math.min(MAX_RETRY_MS, retryDelay * 2)
  retryTimer = window.setTimeout(() => {
    retryTimer = undefined
    void flushProctorQueue()
  }, delay)
}

async function flushOnce(): Promise<boolean> {
  const db = await openDB()
  let chunks: QueuedChunk[]
  try {
    chunks = db ? await idbGetAll<QueuedChunk>(db, CHUNKS) : [...memoryChunks]
  } catch {
    chunks = [...memoryChunks]
  }
  chunks.sort((a, b) => a.videoId - b.videoId || a.seq - b.seq || (a.id ?? 0) - (b.id ?? 0))

  for (const chunk of chunks) {
    const outcome = await uploadChunk(chunk)
    if (outcome === 'retry') return false
    await deleteChunkRecord(chunk)
    incrementChunkCount(chunk.contestId, chunk.videoId, -1)
  }

  let finishes: QueuedFinish[]
  try {
    finishes = db ? await idbGetAll<QueuedFinish>(db, FINISHES) : [...memoryFinishes]
  } catch {
    finishes = [...memoryFinishes]
  }
  finishes.sort((a, b) => a.createdAt - b.createdAt)
  let chunksLeft: QueuedChunk[]
  try {
    chunksLeft = db ? await idbGetAll<QueuedChunk>(db, CHUNKS) : [...memoryChunks]
  } catch {
    chunksLeft = [...memoryChunks]
  }
  const blockedVideos = new Set(chunksLeft.map((c) => videoKey(c.contestId, c.videoId)))
  for (const finish of finishes) {
    if (blockedVideos.has(finish.key)) continue
    const outcome = await uploadFinish(finish)
    if (outcome === 'retry') return false
    await deleteFinishRecord(finish)
    pendingFinishKeys.delete(finish.key)
    emit()
  }
  return true
}

export function flushProctorQueue(): Promise<void> {
  if (flushing) {
    rerun = true
    return flushing
  }
  const current = (async () => {
    do {
      rerun = false
      const ok = await flushOnce()
      if (!ok) {
        scheduleRetry()
        return
      }
      clearFailing()
      retryDelay = 2000
      if (pendingChunksCount > 0 || pendingFinishKeys.size > 0) rerun = true
    } while (rerun)
  })()
  flushing = current
  return current.finally(() => {
    if (flushing === current) flushing = null
    if (rerun) {
      rerun = false
      if (failing) scheduleRetry()
      else scheduleProctorFlush(0)
    }
  })
}

function scheduleProctorFlush(delay: number) {
  if (flushing) {
    rerun = true
    return
  }
  if (retryTimer !== undefined) {
    if (delay > 0) return
    window.clearTimeout(retryTimer)
    retryTimer = undefined
  }
  if (delay <= 0) {
    void flushProctorQueue()
    return
  }
  retryTimer = window.setTimeout(() => {
    retryTimer = undefined
    void flushProctorQueue()
  }, delay)
}

/** Restores the queue after a reload and starts retrying when the network returns. */
export function initProctorQueue() {
  if (started || typeof window === 'undefined') return
  started = true
  window.addEventListener('online', () => {
    retryDelay = 2000
    if (retryTimer !== undefined) {
      window.clearTimeout(retryTimer)
      retryTimer = undefined
    }
    void flushProctorQueue()
  })
  hydrate = (async () => {
    const db = await openDB()
    try {
      const chunks = db ? await idbGetAll<QueuedChunk>(db, CHUNKS) : [...memoryChunks]
      const finishes = db ? await idbGetAll<QueuedFinish>(db, FINISHES) : [...memoryFinishes]
      pendingChunksCount = 0
      pendingByVideo.clear()
      pendingFinishKeys.clear()
      for (const c of chunks) {
        const key = videoKey(c.contestId, c.videoId)
        pendingByVideo.set(key, (pendingByVideo.get(key) ?? 0) + 1)
        pendingChunksCount++
      }
      for (const f of finishes) pendingFinishKeys.add(f.key)
      emit()
      if (chunks.length || finishes.length) void flushProctorQueue()
    } catch {
      // Ignore a broken IndexedDB; future chunks use the memory fallback.
    }
  })()
}

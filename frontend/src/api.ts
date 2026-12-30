// Typed client for the server API.

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public detail?: string,
  ) {
    super(code)
  }
}

// Difference between the server clock and the local one: contest timers must
// not depend on the participant's computer clock.
let clockOffset = 0
export const serverNow = () => Date.now() + clockOffset

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: 'same-origin' }
  if (method !== 'GET' && method !== 'DELETE') {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body ?? {})
  }
  let res: Response
  try {
    res = await fetch('/api' + path, init)
  } catch {
    throw new ApiError(0, 'network')
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? 'internal', data?.detail)
  }
  if (data && typeof data.now === 'string') {
    clockOffset = new Date(data.now).getTime() - Date.now()
  }
  return data as T
}

export const get = <T>(path: string) => api<T>('GET', path)

export type Role = 'participant' | 'observer' | 'admin'
export type Dbms = 'postgres' | 'oracle'
export type ProctorMode = 'snapshots' | 'video' | 'live'

export interface User {
  id: number
  email: string
  role: Role
  lastName: string
  firstName: string
  middleName: string
  course: number | null
  group: string
  isActive: boolean
  emailVerified: boolean
  googleLinked: boolean
  hasPassword: boolean
  createdAt: string
}

export interface UserChange {
  id: number
  userId: number
  userName: string
  userEmail: string
  byName: string
  at: string
  changes: { field: string; old: unknown; new: unknown }[]
  comment: string
}

export type RegistrationMode = 'open' | 'domain' | 'invite'

export interface PasskeyInfo {
  id: number
  name: string
  createdAt: string
  lastUsedAt: string | null
}

export interface Me {
  user: User | null
  dbms: Dbms[]
  googleEnabled: boolean
  /** Outgoing mail is configured: password-reset links can be sent. */
  mailEnabled: boolean
  /** How new participant accounts may be registered. */
  registrationMode: RegistrationMode
  /** E-mail domains allowed in domain registration mode. */
  registrationDomains: string[]
  /** The server has a valid WebAuthn configuration. */
  passkeysEnabled: boolean
  /** Offer a new account to create its first passkey. */
  passkeyPrompt: boolean
  /** RUN_INTERVAL: the minimum pause between two trial runs of a user. */
  runIntervalMs: number
  /** SUBMIT_INTERVAL: the minimum pause between two submissions of a participant. */
  submitIntervalMs: number
}

/** An exam (control work) may contain script tasks and limit the attempts per task. */
export type ContestKind = 'olympiad' | 'exam'

export interface Contest {
  id: number
  kind: ContestKind
  title: string
  description: string
  /** Service fields below are only sent to signed-in users; guests receive a public subset. */
  schemaId?: number | null
  startsAt: string
  endsAt: string
  isPublished: boolean
  /** Submissions allowed per task; null is unlimited. */
  maxAttempts?: number | null
  /** Screen capture proctoring is required during the contest. */
  proctoringEnabled: boolean
  /** Snapshots, low-fps screen video or live streaming with recording. */
  proctoringMode?: ProctorMode
  /** How often a compressed screen snapshot is taken, seconds. */
  proctoringIntervalSec?: number
  /** Video quality override for this contest; empty means the global default. */
  proctoringQuality?: string
  /** The exam uses variants: each has its own set of tasks. */
  variantsEnabled?: boolean
  /** Correct auto-checked solutions are worth less after earlier solvers. */
  dynamicScoring?: boolean
  /** Percentages for the 1st, 2nd, 3rd and later solvers. */
  dynamicRates?: number[]
  /** Number of variants of the exam. */
  variants?: number
  taskCount: number
  participants: number
}

/** A variant of an exam: a full set of tasks assigned to a participant. */
export interface ExamVariant {
  id: number
  title: string
  position: number
  taskCount?: number
  assignedCount?: number
}

export interface VariantParticipant {
  userId: number
  name: string
  group: string
  course: number | null
  /** null means the variant will be chosen at random on first opening the tasks. */
  variantId: number | null
}

export interface VariantAdminData {
  contestId: number
  variantsEnabled: boolean
  variants: ExamVariant[]
  participants: VariantParticipant[]
}

/** sql: a SELECT query; script: any statements, run on a clean copy of the schema; text: graded by hand; choice: answer options. */
export type TaskKind = 'sql' | 'script' | 'text' | 'choice'

/** An answer option of a choice task. Correct is known only to staff. */
export interface ChoiceOption {
  text: string
  correct?: boolean
}

export interface Task {
  id: number
  position: number
  /** The exam variant the task belongs to. */
  variantId?: number | null
  variantTitle?: string
  /** Staff only: all variants of the shared task, including this copy. */
  variantIds?: number[]
  /** Staff only: archive record shared by copies of the task in variants. */
  archiveId?: number | null
  title: string
  statement: string
  points: number
  kind: TaskKind
  orderMatters: boolean
  /** Graded by the jury. */
  manual: boolean
  /** The DBMS the task may be solved in. */
  dbms: Dbms[]
  solutions?: Partial<Record<Dbms, string>>
  /** Check scripts of a script task (staff only). */
  checks?: Partial<Record<Dbms, string>>
  /** Answer options of a choice task (correct flags: staff only). */
  options?: ChoiceOption[]
  /** Choice task: several options may be correct. */
  multiple?: boolean
  /** Submissions the user has made. */
  attempts: number
  /** Dynamic scoring: the reward for a correct solution right now. */
  currentPoints?: number
  my?: { score: number; pending: boolean; comment?: string }
}

export interface SchemaDiagramInfo {
  diagramType: 'none' | 'image' | 'mermaid'
  diagramMermaid?: string
  imageUrl?: string
}

export type DiagramMode = 'single' | 'per-dbms'

export interface SchemaInfo extends SchemaDiagramInfo {
  id: number
  name: string
  diagramMode?: DiagramMode
  diagrams?: Partial<Record<Dbms, SchemaDiagramInfo>>
  dbms: Dbms[]
}

export interface ContestDetail {
  contest: Contest
  tasks?: Task[]
  schema?: SchemaInfo
  /** The participant's variant in a variant-based exam. */
  variant?: ExamVariant
  /** A participant must start screen capture before tasks and the schema open. */
  proctoringRequired?: boolean
  /** Staff reset this participant's results; further participation is closed. */
  participationBlocked?: boolean
  /** The participant finished the contest early; tasks are closed until the end. */
  participationFinished?: boolean
  /** Latest message left by staff when resetting this participant's results. */
  resetMessage?: { message: string; createdAt: string }
}

export interface ProctorSession {
  id: number
  contestId: number
  userId: number
  userName: string
  group: string
  startedAt: string
  lastSeenAt: string
  endedAt: string | null
  stopCount: number
  status: 'active' | 'stopped' | 'offline'
  online: boolean
  snapshotCount: number
  snapshotBytes: number
  videoCount: number
  videoBytes: number
  lastSnapshotId?: number
  lastSnapshotAt: string | null
  thumbnailUrl?: string
  unackAlerts: number
  flags: string[]
}

export interface ProctorOverview {
  contest: { id: number; title: string; proctoringEnabled: boolean; proctoringMode: ProctorMode; proctoringIntervalSec: number; proctoringQuality?: string }
  sessions: ProctorSession[]
  unackAlerts: number
  storage: { snapshots: number; snapshotBytes?: number; videos: number; videoBytes?: number; bytes: number }
  staleAfterSec: number
  now: string
}

export interface ProctorEvent {
  id: number
  kind: string
  detail?: string
  createdAt: string
  acknowledgedAt?: string | null
}

export interface ProctorSnapshot {
  id: number
  createdAt: string
  width: number
  height: number
  bytes: number
  url: string
}

export interface ProctorVideoMarker {
  offsetMs: number
  stoppedAt: string
  resumedAt: string
}

export interface ProctorVideo {
  id: number
  startedAt: string
  endedAt: string | null
  durationMs: number
  bytes: number
  width: number
  height: number
  mime: string
  processed: boolean
  url: string
  markers: ProctorVideoMarker[]
}

export interface ProctorSessionDetail {
  session: ProctorSession
  events: ProctorEvent[]
  snapshots: ProctorSnapshot[]
  videos: ProctorVideo[]
  now: string
}

export interface ProctorAlert {
  id: number
  contestId: number
  contestTitle: string
  userId: number
  userName: string
  group: string
  sessionId: number
  createdAt: string
  detail?: string
}

export interface ProctorStorageUser {
  userId: number
  userName: string
  group: string
  snapshots: number
  videos: number
  bytes: number
}

export interface ProctorStorage {
  snapshots: number
  videos: number
  bytes: number
  users: ProctorStorageUser[]
}

export interface ErrorReport {
  id: number
  userId?: number
  userName?: string
  userEmail?: string
  userRole?: Role
  message: string
  comment?: string
  pageUrl?: string
  hasImage: boolean
  imageUrl?: string
  imageBytes?: number
  createdAt: string
  resolvedAt: string | null
}

/** A record of the archive of tasks: every task of every contest is kept there, to be added to another contest. */
export interface ArchiveTask {
  id: number
  title: string
  /** In the list the condition is cut short. */
  statement: string
  points: number
  kind: TaskKind
  /** Graded by the jury. */
  manual: boolean
  /** The DBMS the task has reference scripts for. */
  dbms: Dbms[]
  orderMatters: boolean
  solutions?: Partial<Record<Dbms, string>>
  checks?: Partial<Record<Dbms, string>>
  /** Answer options of a choice task and whether several may be correct. */
  options?: ChoiceOption[]
  multiple?: boolean
  /** The contest the record came from. */
  contestTitle: string
  contestKind: ContestKind
  schemaId: number | null
  /** Absent when the schema was deleted. */
  schemaName?: string
  /** Already added to the contest the list was asked about. */
  inContest: boolean
  /** Variants of the contest that already contain this task. */
  variantIds?: number[]
  updatedAt: string
}

export interface ArchiveAddResult {
  added: { archiveId: number; taskId: number }[]
  /** Tasks that do not fit the contest, with the reason. */
  failed: { archiveId: number; title: string; code: string; detail?: string }[]
}

export interface QueryResult {
  columns: { name: string; kind: string }[]
  rows: (string | null)[][]
  rowCount: number
  truncated?: boolean
}

export interface RunOutcome {
  result?: QueryResult
  dbError?: string
  errorCode?: string
  durationMs: number
}

/** Outcome of one statement of a script. */
export interface ScriptOutput {
  sql: string
  tag?: string
  result?: QueryResult
  messages?: string[]
  durationMs: number
}

/** What a script did on a clean copy of the schema. */
export interface ScriptOutcome {
  outputs: ScriptOutput[]
  /** Results of the check script (staff only). */
  check?: QueryResult[]
  dbError?: string
  errorCode?: string
  /** Number of the failed statement, from 1. */
  errorAt?: number
  /** The failed statement belongs to the check script. */
  errorInCheck?: boolean
  durationMs: number
}

export type SubmissionStatus = 'accepted' | 'wrong' | 'error' | 'pending'

export interface SubmitOutcome extends RunOutcome {
  id: number
  status: SubmissionStatus
  score: number
  /** Submissions made for the task, when they are limited. */
  attempts?: number
  script?: ScriptOutcome
}

export interface MySubmission {
  id: number
  dbms: Dbms | ''
  answer: string
  status: SubmissionStatus
  score: number
  error?: string
  createdAt: string
}

export interface LeaderboardData {
  finished?: boolean
  /** Details are hidden until the contest finishes. */
  restricted?: boolean
  /** Guest response while the contest is not finished: aggregate counts only. */
  aggregated?: boolean
  summary?: { participants: number; tasks: number }
  variantsEnabled: boolean
  tasks: { id: number; position: number; title?: string; points?: number; kind?: string; variantId?: number; variantTitle?: string }[]
  rows: {
    place: number
    userId: number
    name?: string
    course?: number | null
    group?: string
    variant?: string
    variantTotal?: number
    cells: Record<string, { score: number; manual?: boolean; pending?: boolean }>
    total: number
    lastAt?: string | null
  }[]
}

/** Suspicion flags derived on the server from the editing telemetry. */
export interface SuspicionInfo {
  score: number
  flags?: string[]
}

/** Answer and page-leave telemetry reported with a submission. */
export interface TelemetryInfo {
  typedChars: number
  pastedChars: number
  pasteCount: number
  maxPaste: number
  firstInputMs: number | null
  activeMs: number
  switches: number
  hiddenMs: number
}

export interface SubmissionRow {
  id: number
  taskId: number
  taskTitle: string
  taskPosition: number
  /** Variant title in a variant-based exam. */
  variant?: string
  userId: number
  userName: string
  group: string
  dbms: Dbms | ''
  status: SubmissionStatus
  score: number
  durationMs: number
  createdAt: string
  suspicion?: SuspicionInfo | null
}

export interface SubmissionDetail {
  submission: SubmissionRow
  answer: string
  error: string
  /** The query result of an sql task, what the script did for a script task. */
  result: QueryResult | ScriptOutcome | null
  telemetry?: TelemetryInfo | null
  task: {
    statement: string
    kind: TaskKind
    points: number
    orderMatters: boolean
    manual: boolean
    /** Choice task: answer options with correct flags. */
    options?: ChoiceOption[]
    multiple?: boolean
  }
  grade: { autoScore: number; manualScore: number | null; comment: string }
  /** sql: the reference query and its result; script: the reference script, the check and its results after the reference. */
  reference?: { dbms: Dbms; sql: string; result?: QueryResult | null; check?: string; results?: QueryResult[] }
}

export interface PlagSide {
  submissionId: number
  userId: number
  userName: string
  group: string
  sql: string
  createdAt: string
}

export interface PlagPair {
  taskId: number
  taskTitle: string
  taskPosition: number
  a: PlagSide
  b: PlagSide
  aOthers: number
  bOthers: number
  text: number
  structure: number
  score: number
  tokens: number
}

export interface PlagGroup {
  taskId: number
  taskTitle: string
  taskPosition: number
  tokens: number
  identical: boolean
  members: PlagSide[]
}

export interface PlagReport {
  groups: PlagGroup[]
  pairs: PlagPair[]
}

export interface Deployment {
  dbms: Dbms
  script?: string
  status: 'ok' | 'error' | 'pending'
  error?: string
  deployedAt: string | null
}

export interface DbSchema extends SchemaDiagramInfo {
  id: number
  name: string
  description: string
  diagramMode: DiagramMode
  diagrams?: Partial<Record<Dbms, SchemaDiagramInfo>>
  deployments: Deployment[]
  contests: number
  updatedAt: string
  warnings?: string[]
}

export interface Invite {
  id: number
  code: string
  role: Role
  createdAt: string
  usedAt: string | null
  usedBy: string | null
}

export interface DbmsStatus {
  name: Dbms
  online: boolean
  error?: string
  version: string
  pingMs: number
  maxConns: number
  openConns: number
  busyConns: number
  active: number
  queued: number
  total: number
  failed: number
  timeouts: number
  avgMs: number
  /** Copies of the schemas for scripts: slots and how many are busy. */
  copies: number
  copiesBusy: number
}

/** Limits of participant requests: the environment gives the defaults, an administrator can change them. */
export interface Limits {
  queryTimeoutMs: number
  scriptTimeoutMs: number
  maxRows: number
  runIntervalMs: number
  submitIntervalMs: number
  /** Queries running at once, by DBMS in use. */
  maxConns: Partial<Record<Dbms, number>>
}

/** A DBMS that may not follow new limits. */
export interface LimitWarning {
  dbms: Dbms
  /** apply_failed: the new timeout applies when the DBMS reconnects; too_many_conns: PostgreSQL gives the queries only `room` connections. */
  code: 'apply_failed' | 'too_many_conns'
  detail?: string
  room?: number
}

export interface LimitsState {
  limits: Limits
  limitDefaults: Limits
  /** The limits were changed on the status page and take precedence over the environment. */
  limitsSaved: boolean
  /** [min, max] of each limit an administrator may set; maxConns: of each DBMS. */
  limitBounds: Record<keyof Limits, [number, number]>
  /** After a change. */
  warnings?: LimitWarning[] | null
}

export interface ProctorRetention {
  days: number
  defaultDays: number
  saved: boolean
  minDays: number
  maxDays: number
}

export interface ProctorVideoPreset {
  key: string
  width: number
  height: number
  fps: number
  bitrate: number
}

export interface ProctorVideoQuality {
  quality: string
  defaultQuality: string
  saved: boolean
  presets: ProctorVideoPreset[]
}

export interface ProctorSystemMetrics {
  activeSessions: number
  pendingChunks: number
  pendingSessions: number
  mergePending: number
  mergeRunning: number
  ffmpeg: {
    errors: number
    lastError?: { at: string; operation: string; videoId?: number; message: string } | null
  }
  storage: { freeBytes?: number; totalBytes?: number; usedBytes?: number; error?: string }
  deploy: {
    startedAt: string
    uptimeSec: number
    deployedAt?: string | null
    buildSeconds?: number | null
    deploySeconds?: number | null
    commit?: string
  }
}

export interface SystemStatus extends LimitsState {
  dbms: DbmsStatus[]
  proctorRetention: ProctorRetention
  proctorVideoQuality: ProctorVideoQuality
  proctor: ProctorSystemMetrics
  app: {
    goroutines: number
    memoryMb: number
    heapMb: number
    cpus: number
    dbConns: number
    dbBusyConns: number
    dbMaxConns: number
    users: number
    sessions: number
  }
}

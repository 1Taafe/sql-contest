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

export interface Me {
  user: User | null
  dbms: Dbms[]
  googleEnabled: boolean
}

export interface Contest {
  id: number
  title: string
  description: string
  schemaId: number | null
  startsAt: string
  endsAt: string
  isPublished: boolean
  taskCount: number
  participants: number
}

export interface Task {
  id: number
  position: number
  title: string
  statement: string
  points: number
  kind: 'sql' | 'text'
  orderMatters: boolean
  solutions?: Partial<Record<Dbms, string>>
  my?: { score: number; pending: boolean; comment?: string }
}

export interface SchemaInfo {
  id: number
  name: string
  diagramType: 'none' | 'image' | 'mermaid'
  diagramMermaid?: string
  imageUrl?: string
  dbms: Dbms[]
}

export interface ContestDetail {
  contest: Contest
  tasks?: Task[]
  schema?: SchemaInfo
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

export type SubmissionStatus = 'accepted' | 'wrong' | 'error' | 'pending'

export interface SubmitOutcome extends RunOutcome {
  id: number
  status: SubmissionStatus
  score: number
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
  tasks: { id: number; position: number; title: string; points: number; kind: string }[]
  rows: {
    place: number
    userId: number
    name: string
    course: number | null
    group: string
    cells: Record<string, { score: number; manual?: boolean; pending?: boolean }>
    total: number
    lastAt: string | null
  }[]
}

/** Suspicion flags derived on the server from the editing telemetry. */
export interface SuspicionInfo {
  score: number
  flags?: string[]
}

/** Editing telemetry reported by the SQL editor with a submission. */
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
  result: QueryResult | null
  telemetry?: TelemetryInfo | null
  task: { statement: string; kind: 'sql' | 'text'; points: number; orderMatters: boolean }
  grade: { autoScore: number; manualScore: number | null; comment: string }
  reference?: { dbms: Dbms; sql: string; result: QueryResult | null }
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

export interface DbSchema {
  id: number
  name: string
  description: string
  diagramType: 'none' | 'image' | 'mermaid'
  diagramMermaid: string
  imageUrl?: string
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
}

export interface SystemStatus {
  dbms: DbmsStatus[]
  limits: { queryTimeoutMs: number; maxRows: number; runIntervalMs: number; submitIntervalMs: number }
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

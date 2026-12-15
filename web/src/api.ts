// Typed client for the Go API. The server is the source of truth; nothing
// about a session is kept in localStorage.

export type Gender = 'M' | 'F'
export type Level = 'Y' | 'Y+' | 'TBY' | 'TB-' | 'TB' | 'TB+'
export type PlayerStatus = 'WAITING' | 'PLAYING' | 'RESTING'

export interface Player {
  id: number
  name: string
  gender: Gender
  level: Level
  is_regular: boolean
  monthly_fee: number
  note: string
}

export interface Settings {
  fee_male: number
  fee_female: number
  court_fee: number
  gender_gap_threshold: number
  balance_threshold: number
  repeat_lookback: number
  /** Expected margin (21-point game) per point of team level difference. */
  rating_points_per_level: number
  /** Points off the expected margin before a level change is suggested. */
  rating_suggest_margin: number
}

export interface Session {
  id: number
  date: string
  start_time: string | null
  end_time: string | null
  status: 'OPEN' | 'ENDED'
  court_count: number
  fee_male: number
  fee_female: number
  court_fee: number
}

export interface Match {
  id: number
  status: 'DRAFT' | 'ONGOING' | 'FINISHED'
  started_at: string | null
  team_a: number[]
  team_b: number[]
  diff: number
  balanced: boolean
}

export interface Court {
  id: number
  index: number
  status: 'EMPTY' | 'IN_USE'
  match: Match | null
}

export interface SessionPlayer {
  id: number
  player_id: number
  name: string
  gender: Gender
  level: Level
  is_regular: boolean
  status: PlayerStatus
  matches_played: number
  consecutive_rest: number
  fee: number
  fee_override: number | null
  is_paid: boolean
  held: boolean
  waitingForGroup: boolean
  queue_position: number
  /** ID of the player's SessionGroup; 0 means none. */
  group: number
}

/** Together: the group's next match is a pair teaming up or all four on
 * one court. Split: its members play apart until everyone has played. */
export type GroupPhase = 'TOGETHER' | 'SPLIT'

export interface SessionGroup {
  id: number
  /** Number shown to the host: N1, N2, … */
  no: number
  phase: GroupPhase
  size: number
}

/** Picks a group: an existing one, a new one, or none (empty object). */
export interface GroupChoice {
  group_id?: number
  new_group?: boolean
}

export interface Fees {
  expected: number
  collected: number
  outstanding: number
}

export interface SessionState {
  session: Session
  courts: Court[]
  players: SessionPlayer[]
  groups: SessionGroup[]
  fees: Fees
}

export type TransactionType = 'income' | 'expense'

export interface Transaction {
  id: number
  session_id: number | null
  player_id: number | null
  player_name: string
  type: TransactionType
  category: string
  amount: number
  note: string
  date: string
  auto: boolean
}

export interface Totals {
  income: number
  expense: number
  profit: number
}

export interface MonthSummary extends Totals {
  month: string
  session_count: number
}

export interface Summary extends Totals {
  months: MonthSummary[]
}

export interface SessionRow extends Totals {
  session: Session
  player_count: number
  male: number
  female: number
  casual: number
  regular: number
  fees: Fees
  fee_income: number
  other_income: number
}

export interface MonthReport extends Totals {
  month: string
  session_count: number
  avg_income: number
  avg_profit: number
  categories: { category: string; type: TransactionType; amount: number }[]
  regular_income: number
  regular_payments: { player_id: number; name: string; amount: number }[]
  casual_income: number
  other_income: number
  sessions: SessionRow[]
  unlinked: Transaction[]
  unlinked_totals: Totals
}

export interface MatchRecordPlayer {
  session_player_id: number
  player_id: number
  name: string
  gender: Gender
  level: Level
}

/** A finished match; score_a/score_b are both null until the host enters them. */
export interface MatchRecord {
  id: number
  session_id: number
  session_date: string
  court_index: number
  started_at: string | null
  finished_at: string | null
  score_a: number | null
  score_b: number | null
  team_a: MatchRecordPlayer[]
  team_b: MatchRecordPlayer[]
}

export interface LevelChange {
  player_id: number
  name: string
  team: 'A' | 'B'
  from: Level
  to: Level
}

/** Shown after a score far from what the levels predict; the host picks who changes. */
export interface LevelSuggestion {
  better: 'A' | 'B'
  deviation: number
  changes: LevelChange[]
}

export interface ScoreResult extends MatchRecord {
  level_suggestion: LevelSuggestion | null
}

export interface PlayerHistory {
  matches: MatchRecord[]
  wins: number
  losses: number
}

export interface SessionReport extends SessionState {
  transactions: Transaction[]
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

let onUnauthorized: () => void = () => {}

/** Registers what happens when the server says the login expired. */
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
    })
  } catch {
    throw new ApiError(0, 'network', 'Không kết nối được máy chủ. Kiểm tra mạng rồi thử lại.')
  }
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // Non-JSON body: handled by the status check below.
  }
  if (!res.ok) {
    const err = (data as { error?: { code: string; message: string } } | null)?.error
    if (res.status === 401 && err?.code === 'unauthorized') onUnauthorized()
    throw new ApiError(res.status, err?.code ?? 'unknown', err?.message ?? 'Có lỗi xảy ra. Vui lòng thử lại.')
  }
  return data as T
}

const get = <T>(path: string) => request<T>('GET', path)
const post = <T>(path: string, body: unknown = {}) => request<T>('POST', path, body)
const put = <T>(path: string, body: unknown) => request<T>('PUT', path, body)
const del = <T>(path: string) => request<T>('DELETE', path)

export const api = {
  me: () => get<{ authenticated: boolean }>('/api/me'),
  login: (username: string, password: string) => post<unknown>('/api/login', { username, password }),
  logout: () => post<unknown>('/api/logout'),

  settings: () => get<Settings>('/api/settings'),
  saveSettings: (s: Settings) => put<Settings>('/api/settings', s),

  players: () => get<Player[]>('/api/players'),
  createPlayer: (p: Omit<Player, 'id'>) => post<Player>('/api/players', p),
  updatePlayer: (p: Player) => put<Player>(`/api/players/${p.id}`, p),
  deletePlayer: (id: number) => del<unknown>(`/api/players/${id}`),
  playerMatches: (id: number) => get<PlayerHistory>(`/api/players/${id}/matches`),
  changeLevels: (changes: { player_id: number; level: Level }[]) => post<Player[]>('/api/players/levels', { changes }),

  currentSession: () => get<SessionState | null>('/api/session/current'),
  createSession: (body: { court_count: number; fee_male: number; fee_female: number; court_fee: number }) =>
    post<SessionState>('/api/sessions', body),
  endSession: (id: number) => post<SessionState>(`/api/sessions/${id}/end`),
  sessionMatches: (id: number) => get<MatchRecord[]>(`/api/sessions/${id}/matches`),
  setCourtCount: (id: number, court_count: number) => put<SessionState>(`/api/sessions/${id}/courts`, { court_count }),
  checkIn: (sessionId: number, player_id: number, group: GroupChoice = {}) =>
    post<SessionState>(`/api/sessions/${sessionId}/players`, { player_id, ...group }),
  removeFromSession: (id: number) => del<SessionState>(`/api/session-players/${id}`),
  setStatus: (id: number, status: PlayerStatus) => put<SessionState>(`/api/session-players/${id}/status`, { status }),
  setPayment: (id: number, body: { is_paid?: boolean; fee_override?: number | null }) =>
    put<SessionState>(`/api/session-players/${id}/payment`, body),
  setGroup: (id: number, group: GroupChoice) => put<SessionState>(`/api/session-players/${id}/group`, group),

  propose: (courtId: number) => post<SessionState>(`/api/courts/${courtId}/propose`),
  swap: (matchId: number, out_id: number, in_id: number) => put<SessionState>(`/api/matches/${matchId}/swap`, { out_id, in_id }),
  confirm: (matchId: number, force: boolean) => post<SessionState>(`/api/matches/${matchId}/confirm`, { force }),
  dismiss: (matchId: number) => del<SessionState>(`/api/matches/${matchId}`),
  finish: (matchId: number) => post<SessionState>(`/api/matches/${matchId}/finish`),
  /** Null for both clears the score. */
  setScore: (matchId: number, score_a: number | null, score_b: number | null) =>
    put<ScoreResult>(`/api/matches/${matchId}/score`, { score_a, score_b }),
  /** Fire-and-forget finish that survives the page closing (undo window cut short). */
  finishOnLeave: (matchId: number) => {
    fetch(`/api/matches/${matchId}/finish`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
      credentials: 'same-origin',
      keepalive: true,
    }).catch(() => {})
  },

  transactions: (month: string) => get<Transaction[]>(`/api/transactions?month=${month}`),
  createTransaction: (t: Partial<Transaction>) => post<Transaction>('/api/transactions', t),
  deleteTransaction: (id: number) => del<unknown>(`/api/transactions/${id}`),

  summary: () => get<Summary>('/api/reports/summary'),
  monthReport: (month: string) => get<MonthReport>(`/api/reports/months/${month}`),
  sessionReport: (id: number) => get<SessionReport>(`/api/reports/sessions/${id}`),
}

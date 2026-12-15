import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, type LevelSuggestion, type MatchRecord, type MatchRecordPlayer, type PlayerHistory } from './api'
import { dateVN, timeVN } from './format'
import { buzz, ErrorBanner, Field, Sheet, useAction } from './ui'

const MAX_POINTS = 99

/** Finished matches of a session, newest first, with score entry. */
export function SessionMatchHistory({ sessionId, refreshKey = 0 }: { sessionId: number; refreshKey?: number }) {
  const [matches, setMatches] = useState<MatchRecord[] | null>(null)
  const { error, setError, run } = useAction()

  const load = useCallback(() => run(() => api.sessionMatches(sessionId)).then((m) => m && setMatches(m)), [sessionId, run])
  useEffect(() => {
    load()
  }, [load, refreshKey])

  return (
    <>
      <ErrorBanner message={error} onClose={() => setError(null)} />
      {matches === null ? (
        <p className="empty">Đang tải lịch sử trận…</p>
      ) : matches.length === 0 ? (
        <p className="empty">Chưa có trận nào kết thúc trong buổi này.</p>
      ) : (
        <MatchList matches={matches} onSaved={load} />
      )}
    </>
  )
}

/** A player's finished matches across sessions, with the win/loss tally. */
export function PlayerMatchHistory({ playerId }: { playerId: number }) {
  const [history, setHistory] = useState<PlayerHistory | null>(null)
  const { error, setError, run } = useAction()

  const load = useCallback(() => run(() => api.playerMatches(playerId)).then((h) => h && setHistory(h)), [playerId, run])
  useEffect(() => {
    load()
  }, [load])

  return (
    <section className="stack">
      <div className="section-head">
        <h2>Lịch sử trận</h2>
        {history && history.matches.length > 0 && (
          <span className="history-tally">
            <b className="pos">Thắng {history.wins}</b> · <b className="neg">Thua {history.losses}</b>
          </span>
        )}
      </div>
      <ErrorBanner message={error} onClose={() => setError(null)} />
      {history === null ? (
        <p className="empty">Đang tải…</p>
      ) : history.matches.length === 0 ? (
        <p className="empty">Người này chưa đánh trận nào.</p>
      ) : (
        <MatchList matches={history.matches} highlight={playerId} withDate onSaved={load} />
      )}
    </section>
  )
}

function MatchList({
  matches,
  highlight,
  withDate,
  onSaved,
}: {
  matches: MatchRecord[]
  highlight?: number
  withDate?: boolean
  onSaved: () => void
}) {
  const [editing, setEditing] = useState<MatchRecord | null>(null)
  return (
    <>
      <ul className="history">
        {matches.map((m) => {
          const scored = m.score_a !== null && m.score_b !== null
          const winA = scored && m.score_a! > m.score_b!
          return (
            <li key={m.id}>
              <button className="history-row" onClick={() => setEditing(m)} aria-label={`Tỉ số trận sân ${m.court_index}`}>
                <span className="history-meta">
                  {withDate && `${dateVN(m.session_date)} · `}Sân {m.court_index} · {timeVN(m.started_at)}
                </span>
                <span className="history-teams">
                  <Team players={m.team_a} won={scored && winA} highlight={highlight} />
                  <span className="history-score">
                    {scored ? (
                      <>
                        <b className={winA ? 'win' : ''}>{m.score_a}</b>–<b className={winA ? '' : 'win'}>{m.score_b}</b>
                      </>
                    ) : (
                      <span className="history-noscore">Nhập tỉ số</span>
                    )}
                  </span>
                  <Team players={m.team_b} won={scored && !winA} highlight={highlight} right />
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      {editing && (
        <ScoreSheet match={editing} onClose={() => setEditing(null)} onSaved={onSaved} />
      )}
    </>
  )
}

function Team({ players, won, highlight, right }: { players: MatchRecordPlayer[]; won: boolean; highlight?: number; right?: boolean }) {
  return (
    <span className={`history-team${right ? ' history-team-right' : ''}${won ? ' win' : ''}`}>
      {players.map((p) => (
        <span key={p.session_player_id} className={p.player_id === highlight ? 'me' : ''}>
          {p.name}
        </span>
      ))}
    </span>
  )
}

const names = (ps: MatchRecordPlayer[]) => ps.map((p) => p.name).join(', ')

/** Enters the score; when it is far from what the levels predict, the sheet
 * turns into a level suggestion instead of closing. */
function ScoreSheet({ match, onClose, onSaved }: { match: MatchRecord; onClose: () => void; onSaved: () => void }) {
  const [a, setA] = useState(match.score_a?.toString() ?? '')
  const [b, setB] = useState(match.score_b?.toString() ?? '')
  const [suggestion, setSuggestion] = useState<LevelSuggestion | null>(null)
  const { busy, error, setError, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const sa = Number(a)
    const sb = Number(b)
    if (a === '' || b === '' || !Number.isInteger(sa) || !Number.isInteger(sb) || sa < 0 || sb < 0 || sa > MAX_POINTS || sb > MAX_POINTS) {
      setError(`Nhập điểm mỗi đội từ 0 đến ${MAX_POINTS}.`)
      return
    }
    if (sa === sb) {
      setError('Tỉ số không được hòa.')
      return
    }
    const res = await run(() => api.setScore(match.id, sa, sb))
    if (res === undefined) return
    onSaved()
    if (res.level_suggestion) setSuggestion(res.level_suggestion)
    else onClose()
  }

  const clear = async () => {
    if ((await run(() => api.setScore(match.id, null, null))) === undefined) return
    onSaved()
    onClose()
  }

  if (suggestion) return <SuggestionSheet match={match} suggestion={suggestion} onClose={onClose} onChanged={onSaved} />

  return (
    <Sheet title={`Tỉ số sân ${match.court_index} · ${timeVN(match.started_at)}`} onClose={onClose}>
      <form className="stack" onSubmit={submit}>
        <ErrorBanner message={error} onClose={() => setError(null)} />
        <div className="row-2">
          <Field label={names(match.team_a)}>
            <input inputMode="numeric" pattern="[0-9]*" value={a} onChange={(e) => setA(e.target.value.replace(/\D/g, ''))} placeholder="21" autoFocus />
          </Field>
          <Field label={names(match.team_b)}>
            <input inputMode="numeric" pattern="[0-9]*" value={b} onChange={(e) => setB(e.target.value.replace(/\D/g, ''))} placeholder="17" />
          </Field>
        </div>
        <button className="btn btn-primary" disabled={busy}>
          {busy ? 'Đang lưu…' : 'Lưu tỉ số'}
        </button>
        {match.score_a !== null && (
          <button type="button" className="btn btn-danger-quiet" disabled={busy} onClick={clear}>
            Xóa tỉ số
          </button>
        )}
      </form>
    </Sheet>
  )
}

function SuggestionSheet({
  match,
  suggestion,
  onClose,
  onChanged,
}: {
  match: MatchRecord
  suggestion: LevelSuggestion
  onClose: () => void
  onChanged: () => void
}) {
  // Nobody is ticked: one doubles match cannot say which teammate made the difference.
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const { busy, error, setError, run } = useAction()
  const better = suggestion.better === 'A' ? match.team_a : match.team_b
  const ups = suggestion.changes.filter((c) => c.team === suggestion.better)
  const downs = suggestion.changes.filter((c) => c.team !== suggestion.better)

  const toggle = (id: number) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  const apply = async () => {
    const changes = suggestion.changes.filter((c) => picked.has(c.player_id)).map((c) => ({ player_id: c.player_id, level: c.to }))
    if ((await run(() => api.changeLevels(changes))) === undefined) return
    buzz()
    onChanged()
    onClose()
  }

  const group = (title: string, list: LevelSuggestion['changes']) =>
    list.length > 0 && (
      <fieldset className="suggest-group">
        <legend>{title}</legend>
        {list.map((c) => (
          <label key={c.player_id} className="check suggest-row">
            <input type="checkbox" checked={picked.has(c.player_id)} onChange={() => toggle(c.player_id)} />
            <span className="suggest-name">{c.name}</span>
            <span className="suggest-step">
              {c.from} → <b>{c.to}</b>
            </span>
          </label>
        ))}
      </fieldset>
    )

  return (
    <Sheet title="Gợi ý chỉnh level" onClose={onClose}>
      <div className="stack">
        <ErrorBanner message={error} onClose={() => setError(null)} />
        <p className="suggest-lead">
          Đã lưu tỉ số. <b>{names(better)}</b> đánh hơn kỳ vọng theo level <b>{suggestion.deviation} điểm</b>.
        </p>
        <p className="hint">Một trận đánh đôi không biết ai đánh hay hơn. Chọn người bạn thấy đúng là cần đổi, hoặc bỏ qua.</p>
        {group('Nâng level', ups)}
        {group('Hạ level', downs)}
        <button className="btn btn-primary" disabled={busy || picked.size === 0} onClick={apply}>
          {busy ? 'Đang đổi…' : picked.size === 0 ? 'Chọn người để đổi level' : `Đổi level ${picked.size} người`}
        </button>
        <button className="btn" disabled={busy} onClick={onClose}>
          Bỏ qua
        </button>
      </div>
    </Sheet>
  )
}

import { useCallback, useEffect, useState } from 'react'
import { api } from './api.js'
import { dateTimeLabel } from './format.js'

const pad = (n) => String(n).padStart(2, '0')
function defaultStart() {
  const d = new Date()
  d.setDate(d.getDate() + 1)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T18:00`
}

export default function Admin() {
  const [theatres, setTheatres] = useState([])
  const [theatreId, setTheatreId] = useState('')
  const [shows, setShows] = useState([])
  const [movie, setMovie] = useState('')
  const [start, setStart] = useState(defaultStart())
  const [duration, setDuration] = useState(150)
  const [msg, setMsg] = useState(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.theatres().then((t) => { setTheatres(t); if (t.length) setTheatreId(String(t[0].id)) }).catch((e) => setMsg({ type: 'error', text: e.message }))
  }, [])

  const loadShows = useCallback(async () => {
    if (!theatreId) return
    try { setShows(await api.shows(theatreId)) } catch (e) { setMsg({ type: 'error', text: e.message }) }
  }, [theatreId])
  useEffect(() => { loadShows() }, [loadShows])

  async function submit(e) {
    e.preventDefault()
    setBusy(true); setMsg(null)
    try {
      const startsAt = new Date(start)
      if (Number.isNaN(startsAt.getTime())) throw new Error('Pick a start date and time.')
      const s = await api.createShow({ theatre_id: Number(theatreId), movie_name: movie, starts_at: startsAt.toISOString(), duration_minutes: Number(duration) })
      setMsg({ type: 'info', text: `Added "${s.movie_name}" on ${dateTimeLabel(s.starts_at)}.` })
      setMovie('')
      loadShows()
    } catch (err) {
      setMsg({ type: 'error', text: err.message })
    } finally { setBusy(false) }
  }

  return (
    <div className="narrow">
      <h1 className="h-display">Add a show</h1>
      <p className="muted">This page is open to everyone in this demo, so no sign-in is needed.</p>
      <form className="panel" onSubmit={submit}>
        <div className="fields">
          <label>Theatre
            <select value={theatreId} onChange={(e) => setTheatreId(e.target.value)} required>
              {theatres.map((t) => <option key={t.id} value={t.id}>{t.name} ({t.city})</option>)}
            </select>
          </label>
          <label>Movie name
            <input value={movie} onChange={(e) => setMovie(e.target.value)} maxLength={120} required />
          </label>
          <label>Starts at
            <input type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} required />
          </label>
          <label>Length in minutes
            <input type="number" min="30" max="300" value={duration} onChange={(e) => setDuration(e.target.value)} required />
          </label>
        </div>
        {msg && <p className={`notice notice--${msg.type}`} role={msg.type === 'error' ? 'alert' : 'status'}>{msg.text}</p>}
        <button className="btn btn--primary btn--wide" disabled={busy}>{busy ? 'Adding…' : 'Add show'}</button>
      </form>

      <h2 className="h-small">Upcoming shows in this theatre</h2>
      {shows.length === 0 ? <p className="empty">Nothing scheduled yet.</p> : (
        <ul className="admin-list">
          {shows.map((s) => (
            <li key={s.id}><strong>{s.movie_name}</strong><span>{dateTimeLabel(s.starts_at)}</span><span className="muted">{s.total_seats - s.available_seats} of {s.total_seats} seats taken</span></li>
          ))}
        </ul>
      )}
    </div>
  )
}

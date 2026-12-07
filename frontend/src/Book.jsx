import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from './api.js'
import { groupByDay, timeLabel } from './format.js'
import ShowView from './ShowView.jsx'

export default function Book({ goBookings }) {
  const [theatres, setTheatres] = useState(null)
  const [theatreId, setTheatreId] = useState(null)
  const [shows, setShows] = useState(null)
  const [showId, setShowId] = useState(null)
  const [error, setError] = useState('')
  const panelRef = useRef(null)

  // On phones the seat map sits below the showtime list: bring it into view after picking a show.
  useEffect(() => {
    if (showId && window.matchMedia('(max-width: 880px)').matches) panelRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }, [showId])

  useEffect(() => {
    api.theatres()
      .then((t) => { setTheatres(t); if (t.length) setTheatreId(t[0].id) })
      .catch((e) => setError(e.message))
  }, [])

  const loadShows = useCallback(async () => {
    if (!theatreId) return
    try { setShows(await api.shows(theatreId)); setError('') } catch (e) { setError(e.message) }
  }, [theatreId])

  useEffect(() => {
    setShows(null)
    setShowId(null)
    loadShows()
    const t = setInterval(() => { if (!document.hidden) loadShows() }, 10000)
    return () => clearInterval(t)
  }, [loadShows])

  const theatre = theatres?.find((t) => t.id === theatreId)

  return (
    <div className="book">
      <section className="picker" aria-label="Choose a theatre and show">
        <h1 className="h-display">What are we watching?</h1>
        {error && <p className="notice notice--error" role="alert">{error}</p>}

        <h2 className="h-small">Theatre</h2>
        {!theatres ? <p className="muted">Loading theatres…</p> : (
          <div className="theatre-list">
            {theatres.map((t) => (
              <button key={t.id} type="button" className={`theatre ${t.id === theatreId ? 'theatre--on' : ''}`}
                aria-pressed={t.id === theatreId} onClick={() => setTheatreId(t.id)}>
                <strong>{t.name}</strong>
                <span>{t.city}, {t.rows} rows, {t.seat_count} seats</span>
              </button>
            ))}
          </div>
        )}

        <h2 className="h-small">Showtimes{theatre ? ` at ${theatre.name}` : ''}</h2>
        {shows === null ? <p className="muted">Loading showtimes…</p>
          : shows.length === 0 ? <p className="empty">No upcoming shows here yet. An admin can add one on the Admin page.</p>
          : groupByDay(shows).map((g) => (
            <div key={g.key} className="day">
              <h3>{g.label}</h3>
              <div className="show-list">
                {g.shows.map((s) => (
                  <button key={s.id} type="button" className={`show ${s.id === showId ? 'show--on' : ''}`}
                    aria-pressed={s.id === showId} onClick={() => setShowId(s.id)} disabled={s.available_seats === 0}>
                    <span className="show-time">{timeLabel(s.starts_at)}</span>
                    <span className="show-name">{s.movie_name}</span>
                    <span className={`show-left ${s.available_seats <= 10 ? 'show-left--low' : ''}`}>
                      {s.available_seats === 0 ? 'Sold out' : `${s.available_seats} left`}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          ))}
      </section>

      <section className="stage-panel" aria-live="polite" ref={panelRef}>
        {showId
          ? <ShowView key={showId} showId={showId} onChanged={loadShows} goBookings={goBookings} />
          : <div className="empty empty--big"><p>Pick a showtime to see the seat map.</p></div>}
      </section>
    </div>
  )
}

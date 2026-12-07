import { useCallback, useEffect, useMemo, useState } from 'react'
import { api } from './api.js'
import { dateTimeLabel, listJoin, mmss, store, useCountdown } from './format.js'
import SeatMap from './SeatMap.jsx'

const MAX_SEATS = 10

export default function ShowView({ showId, onChanged, goBookings }) {
  const [map, setMap] = useState(null)
  const [loadError, setLoadError] = useState('')
  const [selected, setSelected] = useState([])
  const [booking, setBooking] = useState(null) // a held or just-confirmed booking
  const [notice, setNotice] = useState(null)
  const [busy, setBusy] = useState(false)
  const [name, setName] = useState(store.get('cc_name'))
  const [phone, setPhone] = useState(store.get('cc_phone'))

  const load = useCallback(async () => {
    try { setMap(await api.show(showId)); setLoadError('') } catch (e) { setLoadError(e.message) }
  }, [showId])

  // Poll so people browsing the same show see each other's bookings.
  useEffect(() => {
    load()
    const t = setInterval(() => { if (!document.hidden) load() }, 4000)
    return () => clearInterval(t)
  }, [load])

  const statusOf = useMemo(() => {
    const m = {}
    map?.rows.forEach((r) => r.seats.forEach((s) => { m[s.label] = s.status }))
    return m
  }, [map])

  // If a seat I selected gets taken by someone else, drop it and say so.
  useEffect(() => {
    if (booking || selected.length === 0) return
    const gone = selected.filter((l) => statusOf[l] && statusOf[l] !== 'available')
    if (gone.length) {
      setSelected((s) => s.filter((l) => !gone.includes(l)))
      setNotice({ type: 'error', text: `${listJoin(gone)} ${gone.length > 1 ? 'were' : 'was'} just taken by someone else, so ${gone.length > 1 ? 'they were' : 'it was'} removed from your selection.` })
    }
  }, [statusOf]) // eslint-disable-line react-hooks/exhaustive-deps

  const holding = booking?.status === 'held'
  const remaining = useCountdown(holding ? booking.hold_seconds_left : null, booking?.id)

  useEffect(() => {
    if (holding && remaining === 0) {
      setBooking(null)
      setNotice({ type: 'error', text: 'Your hold ran out and the seats were released. Select your seats again to continue.' })
      load(); onChanged()
    }
  }, [remaining]) // eslint-disable-line react-hooks/exhaustive-deps

  const toggle = (label) => {
    setNotice(null)
    setSelected((s) => {
      if (s.includes(label)) return s.filter((l) => l !== label)
      if (s.length >= MAX_SEATS) {
        setNotice({ type: 'error', text: `You can book up to ${MAX_SEATS} seats at a time.` })
        return s
      }
      return [...s, label]
    })
  }

  async function run(fn) {
    setBusy(true); setNotice(null)
    try { await fn() } finally { setBusy(false) }
  }

  const hold = (e) => {
    e.preventDefault()
    return run(async () => {
      try {
        const b = await api.book(showId, { name, phone, seats: selected, hold: true })
        store.set('cc_name', name); store.set('cc_phone', phone)
        setBooking(b); setSelected([])
      } catch (err) {
        if (err.code === 'seats_unavailable') setSelected((s) => s.filter((l) => !err.seats.includes(l)))
        setNotice({ type: 'error', text: err.message })
      }
      load(); onChanged()
    })
  }

  const confirm = () => run(async () => {
    try {
      setBooking(await api.confirm(booking.id, booking.phone))
      setNotice(null)
    } catch (err) {
      if (err.code === 'hold_expired') setBooking(null)
      setNotice({ type: 'error', text: err.message })
    }
    load(); onChanged()
  })

  const release = () => run(async () => {
    try {
      await api.cancel(booking.id, booking.phone)
      setBooking(null)
      setNotice({ type: 'info', text: 'Seats released. Pick again whenever you are ready.' })
    } catch (err) {
      setNotice({ type: 'error', text: err.message })
    }
    load(); onChanged()
  })

  if (!map) return <div className="empty empty--big"><p>{loadError || 'Loading seat map…'}</p></div>

  const { show } = map
  const mine = booking && booking.status !== 'cancelled' ? booking.seats : []
  const confirmed = booking?.status === 'confirmed'

  return (
    <div className="showview">
      <header className="show-head">
        <div>
          <h2 className="h-title">{show.movie_name}</h2>
          <p className="muted">{show.theatre_name} · {dateTimeLabel(show.starts_at)} · {show.duration_minutes} min</p>
        </div>
        <p className="avail"><strong>{map.available}</strong> seats left</p>
      </header>

      {loadError && <p className="notice notice--error" role="alert">{loadError}</p>}

      <SeatMap rows={map.rows} selected={selected} mine={mine} onToggle={booking ? () => {} : toggle} />

      {notice && <p className={`notice notice--${notice.type}`} role={notice.type === 'error' ? 'alert' : 'status'}>{notice.text}</p>}

      {confirmed ? (
        <div className="panel panel--success">
          <h3>You're booked</h3>
          <p>Booking #{booking.id} for <strong>{booking.name}</strong>: seats <strong>{listJoin(booking.seats)}</strong>.</p>
          <p className="muted">Look it up any time with {booking.phone} on the My bookings page.</p>
          <div className="row">
            <button className="btn btn--primary" onClick={() => { setBooking(null); setNotice(null) }}>Book more seats</button>
            <button className="btn" onClick={goBookings}>View my bookings</button>
          </div>
        </div>
      ) : holding ? (
        <div className="panel panel--hold">
          <div className="hold-head">
            <h3>Seats held for you</h3>
            <span className={`timer ${remaining != null && remaining <= 60 ? 'timer--low' : ''}`} role="timer" aria-label="Time left on hold">{remaining != null ? mmss(remaining) : ''}</span>
          </div>
          <p>Seats <strong>{listJoin(booking.seats)}</strong> are yours until the timer runs out. Confirm to finish the booking.</p>
          <div className="row">
            <button className="btn btn--primary" onClick={confirm} disabled={busy}>Confirm booking</button>
            <button className="btn" onClick={release} disabled={busy}>Release seats</button>
          </div>
        </div>
      ) : (
        <form className="panel" onSubmit={hold}>
          <div className="picked">
            <h3>{selected.length ? `${selected.length} seat${selected.length > 1 ? 's' : ''} selected` : 'Select your seats'}</h3>
            <div className="chips">
              {selected.length === 0 && <span className="muted">Tap seats on the map. You can pick up to {MAX_SEATS}.</span>}
              {[...selected].sort().map((l) => <button type="button" key={l} className="chip" onClick={() => toggle(l)} aria-label={`Remove seat ${l}`}>{l} ×</button>)}
            </div>
          </div>
          <div className="fields">
            <label>Your name
              <input value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" maxLength={80} required />
            </label>
            <label>Phone number
              <input value={phone} onChange={(e) => setPhone(e.target.value)} autoComplete="tel" inputMode="tel" placeholder="+91 98765 43210" required />
            </label>
          </div>
          <button className="btn btn--primary btn--wide" disabled={busy || selected.length === 0}>
            {busy ? 'Holding seats…' : `Hold seats for ${map.hold_minutes} minutes`}
          </button>
        </form>
      )}
    </div>
  )
}

import { useCallback, useEffect, useState } from 'react'
import { api } from './api.js'
import { dateTimeLabel, listJoin, mmss, store, useCountdown } from './format.js'

const STATUS = {
  confirmed: ['Confirmed', 'ok'],
  held: ['On hold', 'hold'],
  cancelled: ['Cancelled', 'off'],
  expired: ['Hold expired', 'off'],
}

function Card({ b, onChanged }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const left = useCountdown(b.status === 'held' ? b.hold_seconds_left : null, `${b.id}-${b.status}`)
  const [label, tone] = STATUS[b.status]
  const live = b.status === 'confirmed' || b.status === 'held'

  async function act(fn) {
    setBusy(true); setErr('')
    try { await fn(); await onChanged() } catch (e) { setErr(e.message); onChanged() } finally { setBusy(false); setAsking(false) }
  }

  return (
    <li className={`bcard ${live ? '' : 'bcard--dim'}`}>
      <div className="bcard-main">
        <div>
          <h3>{b.movie_name}</h3>
          <p className="muted">{b.theatre_name} · {dateTimeLabel(b.starts_at)}</p>
          <div className="chips chips--static">{b.seats.map((s) => <span className="chip chip--static" key={s}>{s}</span>)}</div>
        </div>
        <div className="bcard-side">
          <span className={`status status--${tone}`}>{label}</span>
          <span className="muted">#{b.id}</span>
        </div>
      </div>

      {b.status === 'held' && left != null && <p className="hold-line">Held for you: <strong>{mmss(left)}</strong> left to confirm.</p>}
      {err && <p className="notice notice--error" role="alert">{err}</p>}

      {live && !b.show_started && (
        <div className="row">
          {b.status === 'held' && <button className="btn btn--primary" disabled={busy || left === 0} onClick={() => act(() => api.confirm(b.id, b.phone))}>Confirm booking</button>}
          {!asking
            ? <button className="btn" onClick={() => setAsking(true)} disabled={busy}>{b.status === 'held' ? 'Release seats' : 'Cancel booking'}</button>
            : <>
                <span className="muted">{b.status === 'held' ? 'Release these seats?' : `Cancel and free ${listJoin(b.seats)}?`}</span>
                <button className="btn btn--danger" onClick={() => act(() => api.cancel(b.id, b.phone))} disabled={busy}>Yes, {b.status === 'held' ? 'release' : 'cancel'}</button>
                <button className="btn" onClick={() => setAsking(false)}>Keep it</button>
              </>}
        </div>
      )}
      {live && b.show_started && <p className="muted">This show has started, so the booking can no longer be changed.</p>}
    </li>
  )
}

export default function MyBookings() {
  const [phone, setPhone] = useState(store.get('cc_phone'))
  const [list, setList] = useState(null)
  const [error, setError] = useState('')
  const [searched, setSearched] = useState('')

  const search = useCallback(async (p) => {
    setError('')
    try { setList(await api.bookings(p)); setSearched(p); store.set('cc_phone', p) } catch (e) { setError(e.message); setList(null) }
  }, [])

  useEffect(() => { if (phone) search(phone) }, []) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <div className="narrow">
      <h1 className="h-display">Your bookings</h1>
      <form className="lookup" onSubmit={(e) => { e.preventDefault(); search(phone) }}>
        <label>Phone number used when booking
          <input value={phone} onChange={(e) => setPhone(e.target.value)} inputMode="tel" placeholder="+91 98765 43210" required />
        </label>
        <button className="btn btn--primary">Find bookings</button>
      </form>
      <p className="muted small">Enter the number exactly as you did when booking. Spaces and dashes don't matter, but a country code does.</p>

      {error && <p className="notice notice--error" role="alert">{error}</p>}
      {list && list.length === 0 && <p className="empty">No bookings found for {searched}. Check the number, including any country code.</p>}
      {list && list.length > 0 && <ul className="bookings">{list.map((b) => <Card key={b.id} b={b} onChanged={() => search(searched)} />)}</ul>}
    </div>
  )
}

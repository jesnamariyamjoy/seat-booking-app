import { useEffect, useState } from 'react'

const dayKey = (d) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`

export function dayLabel(iso) {
  const d = new Date(iso)
  const today = new Date()
  const tomorrow = new Date()
  tomorrow.setDate(today.getDate() + 1)
  if (dayKey(d) === dayKey(today)) return 'Today'
  if (dayKey(d) === dayKey(tomorrow)) return 'Tomorrow'
  return d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })
}

export const timeLabel = (iso) =>
  new Date(iso).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })

export const dateTimeLabel = (iso) => `${dayLabel(iso)}, ${timeLabel(iso)}`

export const groupByDay = (shows) => {
  const groups = []
  for (const s of shows) {
    const k = dayKey(new Date(s.starts_at))
    const last = groups[groups.length - 1]
    if (last && last.key === k) last.shows.push(s)
    else groups.push({ key: k, label: dayLabel(s.starts_at), shows: [s] })
  }
  return groups
}

export const listJoin = (items) =>
  items.length <= 2 ? items.join(' and ') : `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`

export const mmss = (s) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`

// Counts down from a "seconds left" value reported by the server. Using the server's
// remaining seconds (not its timestamp) keeps the timer correct even if this device's clock is off.
export function useCountdown(secondsLeft, resetKey) {
  const [deadline, setDeadline] = useState(null)
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    setDeadline(secondsLeft == null ? null : Date.now() + secondsLeft * 1000)
    setNow(Date.now())
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resetKey])
  useEffect(() => {
    if (deadline == null) return undefined
    const t = setInterval(() => setNow(Date.now()), 500)
    return () => clearInterval(t)
  }, [deadline])
  return deadline == null ? null : Math.max(0, Math.ceil((deadline - now) / 1000))
}

export const store = {
  get: (k) => { try { return localStorage.getItem(k) || '' } catch { return '' } },
  set: (k, v) => { try { localStorage.setItem(k, v) } catch { /* private mode */ } },
}

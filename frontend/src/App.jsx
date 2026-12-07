import { useEffect, useState } from 'react'
import Book from './Book.jsx'
import MyBookings from './MyBookings.jsx'
import Admin from './Admin.jsx'

const TABS = [
  { id: 'book', label: 'Book seats' },
  { id: 'bookings', label: 'My bookings' },
  { id: 'admin', label: 'Admin' },
]

const fromHash = () => {
  const h = window.location.hash.replace('#', '')
  return TABS.some((t) => t.id === h) ? h : 'book'
}

export default function App() {
  const [tab, setTab] = useState(fromHash())
  useEffect(() => {
    const onHash = () => setTab(fromHash())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])
  const go = (id) => { window.location.hash = id }

  return (
    <>
      <header className="topbar">
        <a className="brand" href="#book" aria-label="Curtain Call home">
          <svg width="28" height="28" viewBox="0 0 32 32" aria-hidden="true">
            <path d="M5 19a11 11 0 0 1 22 0" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" />
            <rect x="9" y="22" width="6" height="5" rx="2" fill="currentColor" />
            <rect x="17" y="22" width="6" height="5" rx="2" fill="currentColor" opacity=".45" />
          </svg>
          Curtain Call
        </a>
        <nav className="tabs" aria-label="Main">
          {TABS.map((t) => (
            <a key={t.id} href={`#${t.id}`} className={`tab ${tab === t.id ? 'tab--on' : ''} ${t.id === 'admin' ? 'tab--quiet' : ''}`} aria-current={tab === t.id ? 'page' : undefined}>
              {t.label}
            </a>
          ))}
        </nav>
      </header>
      <main className="page">
        {tab === 'book' && <Book goBookings={() => go('bookings')} />}
        {tab === 'bookings' && <MyBookings />}
        {tab === 'admin' && <Admin />}
      </main>
    </>
  )
}

const STATUS_TEXT = {
  available: 'available',
  selected: 'selected',
  mine: 'held for you',
  held: 'held by someone else',
  booked: 'booked',
}

export default function SeatMap({ rows, selected, mine, onToggle }) {
  const maxLen = Math.max(...rows.map((r) => r.seats.length), 1)
  const sel = new Set(selected)
  const own = new Set(mine)

  return (
    <div className="seatmap" style={{ '--cols': maxLen + 1 }}>
      <div className="stage" aria-hidden="true">
        <div className="screen" />
        <span>Screen</span>
      </div>
      <div role="group" aria-label="Seat map" className="rows">
        {rows.map((row) => {
          const aisleAfter = row.seats.length >= 8 ? Math.ceil(row.seats.length / 2) : -1
          return (
            <div className="seat-row" key={row.label}>
              <span className="row-label" aria-hidden="true">{row.label}</span>
              <div className="seats">
                {row.seats.map((s, i) => {
                  const state = own.has(s.label) ? 'mine' : sel.has(s.label) ? 'selected' : s.status
                  const clickable = state === 'available' || state === 'selected'
                  return (
                    <span key={s.label} className="seat-slot">
                      {i === aisleAfter && <span className="aisle" aria-hidden="true" />}
                      <button
                        type="button"
                        className={`seat seat--${state}`}
                        aria-pressed={clickable ? state === 'selected' : undefined}
                        aria-label={`Seat ${s.label}, ${STATUS_TEXT[state]}`}
                        aria-disabled={!clickable}
                        tabIndex={clickable ? 0 : -1}
                        onClick={() => clickable && onToggle(s.label)}
                      >
                        {s.number}
                      </button>
                    </span>
                  )
                })}
              </div>
              <span className="row-label" aria-hidden="true">{row.label}</span>
            </div>
          )
        })}
      </div>
      <ul className="legend" aria-label="Legend">
        <li><i className="seat seat--available" /> Available</li>
        <li><i className="seat seat--selected" /> Your selection</li>
        <li><i className="seat seat--held" /> Held by someone</li>
        <li><i className="seat seat--booked" /> Booked</li>
      </ul>
    </div>
  )
}

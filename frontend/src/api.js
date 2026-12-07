const BASE = import.meta.env.VITE_API_URL || ''

export class ApiError extends Error {
  constructor(status, body) {
    super(body?.message || 'Something went wrong. Please try again.')
    this.status = status
    this.code = body?.code
    this.seats = body?.seats || []
  }
}

async function request(method, path, body) {
  let res
  try {
    res = await fetch(BASE + path, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new ApiError(0, { code: 'network', message: "Can't reach the server. Check your connection and try again." })
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, data?.error || { message: `Unexpected server response (${res.status}).` })
  return data
}

export const api = {
  theatres: () => request('GET', '/api/theatres'),
  shows: (theatreId) => request('GET', `/api/theatres/${theatreId}/shows`),
  show: (showId) => request('GET', `/api/shows/${showId}`),
  createShow: (body) => request('POST', '/api/admin/shows', body),
  book: (showId, body) => request('POST', `/api/shows/${showId}/bookings`, body),
  bookings: (phone) => request('GET', `/api/bookings?phone=${encodeURIComponent(phone)}`),
  confirm: (id, phone) => request('POST', `/api/bookings/${id}/confirm`, { phone }),
  cancel: (id, phone) => request('POST', `/api/bookings/${id}/cancel`, { phone }),
}

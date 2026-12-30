// What our server answers when one visitor sends too many requests (ratelimit.go).
// Any other 429 comes from Spotify and affects everyone.
export const OWN_LIMIT_ERROR = 'too many requests'
export const RATE_LIMITED = 'Rate limit exceeded'

export const retryHint = (r) => {
  const seconds = Number(r.headers.get('Retry-After')) || 60
  return seconds <= 60 ? `${seconds} second${seconds === 1 ? '' : 's'}` : `${Math.ceil(seconds / 60)} minutes`
}

const api = (path) =>
  fetch(path, { credentials: 'include' })
    .then(async (r) => {
      // Check for rate limit (429)
      if (r.status === 429) {
        const body = await r.json().catch(() => ({}))
        const message =
          body.error === OWN_LIMIT_ERROR
            ? `Too many requests. Please try again in ${retryHint(r)}.`
            : 'Spotify rate limit reached. Please try again later.'
        // Trigger rate limit notification
        window.dispatchEvent(new CustomEvent('api-rate-limit', {
          detail: { message }
        }))
        throw new Error(RATE_LIMITED)
      }
      
      try {
        return await r.json()
      } catch (e) {
        return {}
      }
    })
    .catch((e) => ({ error: e.message }))

export default api

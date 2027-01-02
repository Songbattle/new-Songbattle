import { useSyncExternalStore } from 'react'
import api from './api'

// Nothing is loaded from Google before the visitor accepts ads. The answer is
// kept in the browser, also a "no", so that visitors are not asked every time.
const STORAGE_KEY = 'adChoice'
const ASK_AGAIN_MS = 180 * 86400000 // about 6 months
// First-party cookies that Google's ad script sets on this site
const GOOGLE_COOKIES = ['__gads', '__gpi', '__gpi_optout', '__eoi']

function readChoice() {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY))
    const age = Date.now() - saved.at
    if (typeof saved.accepted === 'boolean' && age >= 0 && age < ASK_AGAIN_MS) return saved.accepted
  } catch {
    /* no answer yet, or the storage is blocked */
  }
  return null
}

// unit: the AdSense account and ad unit, null while ads are off
// accepted: null until the visitor has answered
// settingsOpen: the visitor asked to see the question again
let state = { unit: null, accepted: readChoice(), settingsOpen: false }
const listeners = new Set()
let configRequested = false

function update(changes) {
  state = { ...state, ...changes }
  listeners.forEach((listener) => listener())
}

function subscribe(listener) {
  listeners.add(listener)
  if (!configRequested) {
    configRequested = true
    api('/api/config').then((cfg) => cfg?.adsense && update({ unit: cfg.adsense }))
  }
  return () => listeners.delete(listener)
}

export const useAds = () => useSyncExternalStore(subscribe, () => state)

export const openAdSettings = () => update({ settingsOpen: true })
export const closeAdSettings = () => update({ settingsOpen: false })

function deleteGoogleCookies() {
  const parts = window.location.hostname.split('.')
  for (const name of GOOGLE_COOKIES) {
    const expired = `${name}=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT`
    document.cookie = expired
    // They may be set for a parent domain
    for (let i = 0; i < parts.length - 1; i++) document.cookie = `${expired}; domain=${parts.slice(i).join('.')}`
  }
}

export function answerAds(accepted) {
  const withdrawn = state.accepted === true && !accepted
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ accepted, at: Date.now() }))
  } catch {
    /* counts until the page is reloaded */
  }
  update({ accepted, settingsOpen: false })
  if (withdrawn) {
    deleteGoogleCookies()
    // The only way to get rid of a script that already runs
    if (scriptRequested) window.location.reload()
  }
}

let scriptRequested = false

// Requests one ad for the <ins> element that was just added to the page.
export function requestAd(client, onError) {
  const queue = (window.adsbygoogle = window.adsbygoogle || [])
  // Must be set before the first push. Personalized ads would need a consent
  // tool certified by Google (IAB TCF) in the EEA, the UK and Switzerland.
  queue.requestNonPersonalizedAds = 1
  if (!scriptRequested) {
    scriptRequested = true
    const script = document.createElement('script')
    script.async = true
    script.crossOrigin = 'anonymous'
    script.src = `https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=${client}`
    script.onerror = onError // e.g. an ad blocker
    document.head.appendChild(script)
  }
  try {
    queue.push({})
  } catch (e) {
    console.warn('Ad request failed:', e)
    onError()
  }
}

import { useEffect, useRef } from 'react'
import { useAds } from '../utils/ads'

const OFL = { license: 'SIL OFL 1.1', licenseUrl: 'https://openfontlicense.org/open-font-license-official-text/' }

// Third-party work that Songbattle ships or relies on. Keep in step with
// go.mod, package.json, ShareIcon.jsx and cmd/server/fonts/README.md.
const CREDITS = [
  {
    title: 'Fonts and emoji',
    items: [
      { name: 'Noto Sans and Noto Serif', by: 'The Noto Project Authors', url: 'https://fonts.google.com/noto', ...OFL },
      { name: 'Noto Sans CJK', by: 'Adobe and Google', url: 'https://github.com/notofonts/noto-cjk', ...OFL },
      { name: 'Noto Color Emoji', by: 'Google', url: 'https://github.com/googlefonts/noto-emoji', ...OFL },
      {
        name: 'Go fonts',
        by: 'Bigelow & Holmes',
        url: 'https://go.dev/blog/go-fonts',
        license: 'BSD 3-Clause',
        licenseUrl: 'https://github.com/golang/image/blob/master/font/gofont/ttfs/README',
      },
    ],
  },
  {
    title: 'Icons',
    items: [
      {
        name: 'Simple Icons',
        by: 'Simple Icons contributors',
        url: 'https://simpleicons.org',
        license: 'CC0 1.0',
        licenseUrl: 'https://github.com/simple-icons/simple-icons/blob/develop/LICENSE.md',
      },
    ],
  },
  {
    title: 'Software',
    items: [
      {
        name: 'React',
        by: 'Meta Platforms and contributors',
        url: 'https://react.dev',
        license: 'MIT',
        licenseUrl: 'https://github.com/facebook/react/blob/main/LICENSE',
      },
      {
        name: 'Vite',
        by: 'VoidZero and contributors',
        url: 'https://vite.dev',
        license: 'MIT',
        licenseUrl: 'https://github.com/vitejs/vite/blob/main/LICENSE',
      },
      {
        name: 'Go and its image and text libraries',
        by: 'The Go Authors',
        url: 'https://go.dev',
        license: 'BSD 3-Clause',
        licenseUrl: 'https://github.com/golang/go/blob/master/LICENSE',
      },
      {
        name: 'go-text/typesetting',
        by: 'The go-text authors',
        url: 'https://github.com/go-text/typesetting',
        license: 'Unlicense or BSD 3-Clause',
        licenseUrl: 'https://github.com/go-text/typesetting/blob/main/LICENSE',
      },
    ],
  },
  {
    title: 'Services',
    items: [
      { name: 'Spotify', by: 'Music data, covers and players', url: 'https://www.spotify.com' },
      { name: 'Cloudflare', by: 'Delivery and bot protection', url: 'https://www.cloudflare.com' },
      { name: 'Google AdSense', by: 'Ads, only if you accept them', url: 'https://adsense.google.com', onlyWithAds: true },
      { name: 'Lorem Picsum', by: 'Placeholder for missing covers', url: 'https://picsum.photos' },
    ],
  },
]

function ExternalLink({ href, children }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="privacy-link">
      {children}
    </a>
  )
}

function Credits({ onClose }) {
  const { unit: adsOn } = useAds()
  const dialogRef = useRef(null)

  // showModal keeps the focus inside, closes on Escape and returns the focus
  useEffect(() => {
    const dialog = dialogRef.current
    dialog.showModal()
    return () => dialog.close()
  }, [])

  return (
    <dialog
      ref={dialogRef}
      className="credits"
      aria-labelledby="credits-title"
      onClose={onClose}
      onClick={(e) => e.target === dialogRef.current && dialogRef.current.close()}
    >
      <div className="credits-content">
        <div className="credits-header">
          <h2 id="credits-title">Credits</h2>
          <button className="ghost" onClick={() => dialogRef.current.close()} aria-label="Close">✕</button>
        </div>
        <div className="credits-body" tabIndex={0} role="region" aria-labelledby="credits-title">
          <p>Songbattle is built with the work of others. Thank you!</p>
          {CREDITS.map((group) => (
            <section key={group.title}>
              <h3>{group.title}</h3>
              <ul>
                {group.items.filter((item) => adsOn || !item.onlyWithAds).map((item) => (
                  <li key={item.name}>
                    <div>
                      <ExternalLink href={item.url}>{item.name}</ExternalLink>
                      <div className="credits-by">{item.by}</div>
                    </div>
                    {item.license && (
                      <div className="credits-license">
                        <ExternalLink href={item.licenseUrl}>{item.license}</ExternalLink>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      </div>
    </dialog>
  )
}

export default Credits

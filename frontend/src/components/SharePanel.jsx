import { useState, useEffect, useRef } from 'react'
import ShareIcon from './ShareIcon'

// Whether the browser's share dialog accepts an image (phones, Safari, Chrome and Edge on Windows)
const canShareImage = (() => {
  try {
    return !!navigator.canShare?.({ files: [new File([''], 'ranking.png', { type: 'image/png' })] })
  } catch {
    return false
  }
})()
const canCopyImage = typeof ClipboardItem !== 'undefined' && !!navigator.clipboard?.write

function SharePanel({ imageUrl, imageFileName, shareText, link }) {
  const [imageBlob, setImageBlob] = useState(undefined) // undefined: loading, null: failed
  const [copied, setCopied] = useState('') // '' | 'link' | 'image'
  const [error, setError] = useState('')
  const timer = useRef(null)

  useEffect(() => () => clearTimeout(timer.current), [])

  // Have the image ready before the click: Safari only opens the share dialog
  // when navigator.share runs directly in the click handler.
  useEffect(() => {
    if (!imageUrl || !(canShareImage || canCopyImage)) return
    let active = true
    fetch(imageUrl)
      .then((resp) => (resp.ok ? resp.blob() : null))
      .then((blob) => blob && new Blob([blob], { type: 'image/png' }))
      .catch(() => null)
      .then((blob) => active && setImageBlob(blob))
    return () => {
      active = false
    }
  }, [imageUrl])

  const copy = async (what, write) => {
    setError('')
    try {
      await write()
      setCopied(what)
      clearTimeout(timer.current)
      timer.current = setTimeout(() => setCopied(''), 2000)
    } catch {
      setCopied('')
      setError(what === 'link' ? `Couldn't copy. Your link: ${link}` : "Couldn't copy the image. Try downloading it instead.")
    }
  }

  const handleShare = async () => {
    setError('')
    try {
      await navigator.share({
        title: 'Songbattle Results',
        text: shareText,
        url: link,
        ...(imageBlob && { files: [new File([imageBlob], imageFileName, { type: 'image/png' })] }),
      })
    } catch (e) {
      if (e.name !== 'AbortError') setError("Couldn't open the share dialog. Try copying the link instead.")
    }
  }

  const enc = encodeURIComponent
  const textWithLink = `${shareText}\n${link}`
  const networks = [
    { id: 'whatsapp', name: 'WhatsApp', url: `https://wa.me/?text=${enc(textWithLink)}` },
    { id: 'telegram', name: 'Telegram', url: `https://t.me/share/url?url=${enc(link)}&text=${enc(shareText)}` },
    { id: 'x', name: 'X', url: `https://twitter.com/intent/tweet?text=${enc(shareText)}&url=${enc(link)}` },
    { id: 'bluesky', name: 'Bluesky', url: `https://bsky.app/intent/compose?text=${enc(textWithLink)}` },
    { id: 'threads', name: 'Threads', url: `https://www.threads.net/intent/post?text=${enc(textWithLink)}` },
    { id: 'reddit', name: 'Reddit', url: `https://www.reddit.com/submit?url=${enc(link)}&title=${enc(shareText)}` },
    { id: 'linkedin', name: 'LinkedIn', url: `https://www.linkedin.com/sharing/share-offsite/?url=${enc(link)}` },
    { id: 'mail', name: 'Email', url: `mailto:?subject=${enc('Songbattle Results')}&body=${enc(textWithLink)}` },
  ]

  const showShare = !!imageUrl && canShareImage

  return (
    <section className="share-panel" aria-labelledby="share-title">
      <h4 id="share-title">Share your ranking</h4>

      {showShare && (
        <button type="button" className="share-main" onClick={handleShare} disabled={imageBlob === undefined}>
          <ShareIcon name="share" />
          Share image
        </button>
      )}
      {imageUrl && !showShare && (
        <a className="share-main" href={imageUrl} download={imageFileName}>
          <ShareIcon name="download" />
          Download image
        </a>
      )}

      <div className="share-tools">
        <button type="button" onClick={() => copy('link', () => navigator.clipboard.writeText(link))}>
          <ShareIcon name={copied === 'link' ? 'check' : 'link'} />
          {copied === 'link' ? 'Copied!' : 'Copy link'}
        </button>
        {imageUrl && canCopyImage && (
          <button
            type="button"
            disabled={!imageBlob}
            onClick={() => copy('image', () => navigator.clipboard.write([new ClipboardItem({ 'image/png': imageBlob })]))}
          >
            <ShareIcon name={copied === 'image' ? 'check' : 'image'} />
            {copied === 'image' ? 'Copied!' : 'Copy image'}
          </button>
        )}
        {showShare && (
          <a href={imageUrl} download={imageFileName}>
            <ShareIcon name="download" />
            Download
          </a>
        )}
      </div>

      <p className="share-status" role="status">
        {error || (copied && <span className="share-sr-only">{copied === 'link' ? 'Link copied' : 'Image copied'}</span>)}
      </p>

      <p className="share-label">Post it on</p>
      <ul className="share-networks">
        {networks.map((n) => (
          <li key={n.id}>
            <a href={n.url} {...(n.id === 'mail' ? {} : { target: '_blank', rel: 'noopener noreferrer' })}>
              <span className={`share-badge ${n.id}`}>
                <ShareIcon name={n.id} />
              </span>
              {n.name}
            </a>
          </li>
        ))}
      </ul>
    </section>
  )
}

export default SharePanel

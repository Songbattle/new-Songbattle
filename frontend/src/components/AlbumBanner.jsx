import { useEffect, useState } from 'react'
import api from '../utils/api'

// Album highlighted by the admin; opens its battle directly
function AlbumBanner({ onSelect }) {
  const [banner, setBanner] = useState(null)

  useEffect(() => {
    api('/api/banner').then((res) => setBanner(res.banner || null))
  }, [])

  if (!banner) return null
  const images = banner.cover ? [{ url: banner.cover }] : []
  const album = { id: banner.id, name: banner.name, artists: [{ name: banner.artist }], images, type: 'album' }

  return (
    <button type="button" className="album-banner" onClick={() => onSelect(album)}>
      {banner.cover && <img src={banner.cover} alt="" />}
      <span className="album-banner-text">
        <span className="album-banner-label">{banner.label}</span>
        <strong>{banner.name}</strong>
        <span className="muted">{banner.artist}</span>
      </span>
      <span className="album-banner-action">Battle now →</span>
    </button>
  )
}

export default AlbumBanner

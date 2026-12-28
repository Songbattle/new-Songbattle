import { useEffect, useState } from 'react'
import api from '../utils/api'

// Albums highlighted by the admin; each opens its battle directly
function AlbumBanner({ onSelect }) {
  const [banners, setBanners] = useState([])

  useEffect(() => {
    api('/api/banner').then((res) => setBanners(res.banners || []))
  }, [])

  const select = (banner) => {
    const images = banner.cover ? [{ url: banner.cover }] : []
    onSelect({ id: banner.id, name: banner.name, artists: [{ name: banner.artist }], images, type: 'album' })
  }

  if (banners.length === 0) return null
  return (
    <div className="album-banners">
      {banners.map((banner) => (
        <button key={banner.id} type="button" className="album-banner" onClick={() => select(banner)}>
          {banner.cover && <img src={banner.cover} alt="" />}
          <span className="album-banner-text">
            <span className="album-banner-label">{banner.label}</span>
            <strong>{banner.name}</strong>
            <span className="muted">{banner.artist}</span>
          </span>
          <span className="album-banner-action">Battle now →</span>
        </button>
      ))}
    </div>
  )
}

export default AlbumBanner

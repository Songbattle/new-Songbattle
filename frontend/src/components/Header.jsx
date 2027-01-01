function Header({ tokenStatus }) {
  return (
    <header>
      <h1 className="brand">
        <img className="brand-mark" src="/icon.svg" alt="" width="36" height="36" />
        Songbattle
      </h1>
      <div className="top-actions">
        {tokenStatus === false && (
          <div style={{ color: 'var(--muted)', fontSize: '14px' }}>No function available</div>
        )}
      </div>
    </header>
  )
}

export default Header

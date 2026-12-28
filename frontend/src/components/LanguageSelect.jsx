const LANGUAGES = ['ar', 'cs', 'da', 'de', 'el', 'en', 'es', 'fi', 'fr', 'he', 'hi', 'hu', 'id', 'it', 'ja', 'ko',
  'nl', 'no', 'pl', 'pt', 'ro', 'ru', 'sv', 'th', 'tr', 'uk', 'vi', 'zh']
export const languageNames = new Intl.DisplayNames(['en'], { type: 'language' })

// Browser languages; an empty value stands for no particular language
function LanguageSelect({ emptyLabel = 'Everyone', value, onChange, disabled, label }) {
  const codes = !value || LANGUAGES.includes(value) ? LANGUAGES : [...LANGUAGES, value]
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled} aria-label={label}>
      <option value="">{emptyLabel}</option>
      {codes.map((code) => (
        <option key={code} value={code}>{languageNames.of(code)}</option>
      ))}
    </select>
  )
}

export default LanguageSelect

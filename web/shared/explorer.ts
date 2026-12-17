// Block-explorer link building (V25). The configured VELIX_EXPLORER_URL
// is returned verbatim by the API in one of two forms:
//   base:     https://explorer.example/tx     -> base + "/" + hash
//   template: https://explorer.example/tx/{tx} -> placeholder replaced
// Empty config means no link is shown; a URL is never guessed here.
export function explorerTxUrl(configured: string, txHash: string): string {
  if (!configured || !txHash) return ''
  if (configured.includes('{tx}')) {
    return configured.split('{tx}').join(encodeURIComponent(txHash))
  }
  return `${configured.replace(/\/+$/, '')}/${encodeURIComponent(txHash)}`
}

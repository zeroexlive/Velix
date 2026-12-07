// Exact atomic-amount formatting: string arithmetic only, never float.
// Canonical decimals mirror internal/assets registry.
export const ASSET_DECIMALS: Record<string, number> = {
  ETH: 18, BNB: 18, TRX: 6, SOL: 9, TON: 9, USDT: 18,
}

export function formatAtomic(atomic: unknown, decimals: number): string {
  const raw = String(atomic ?? '').trim()
  if (!/^-?\d+$/.test(raw)) return raw === '' ? '—' : raw
  const neg = raw.startsWith('-')
  const digits = (neg ? raw.slice(1) : raw).replace(/^0+(?=\d)/, '')
  if (decimals <= 0) return (neg && digits !== '0' ? '-' : '') + digits
  const padded = digits.padStart(decimals + 1, '0')
  const whole = padded.slice(0, -decimals)
  const frac = padded.slice(-decimals).replace(/0+$/, '')
  const out = frac ? `${whole}.${frac}` : whole
  return neg && out !== '0' ? `-${out}` : out
}

export function formatAssetAtomic(atomic: unknown, assetId: unknown): string {
  const decimals = ASSET_DECIMALS[String(assetId ?? '')]
  return decimals === undefined ? String(atomic ?? '—') : formatAtomic(atomic, decimals)
}

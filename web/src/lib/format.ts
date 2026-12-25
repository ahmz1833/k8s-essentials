const units: Record<string, number> = {
  "": 1, n: 1e-9, u: 1e-6, m: 1e-3, k: 1e3, M: 1e6, G: 1e9, T: 1e12, P: 1e15,
  Ki: 2 ** 10, Mi: 2 ** 20, Gi: 2 ** 30, Ti: 2 ** 40, Pi: 2 ** 50,
}

/** Reads a Kubernetes quantity such as 500m or 8Gi. */
export function quantity(text: string): number {
  const match = /^([0-9.]+(?:[eE][+-]?[0-9]+)?)([a-zA-Z]*)$/.exec(text)
  return match ? Number(match[1]) * (units[match[2] ?? ""] ?? Number.NaN) : Number.NaN
}

export function usedShare(used: string, hard: string): number {
  const share = quantity(used) / quantity(hard)
  return Number.isFinite(share) ? share : 0
}

export function daysUntil(date: string | undefined, now = Date.now()): number {
  return date ? Math.floor((Date.parse(date) - now) / 86_400_000) : Number.POSITIVE_INFINITY
}

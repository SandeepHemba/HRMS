/** The gateway rate-limits /auth/login (default 10/min per IP). Pace logins so a long suite never trips it. */
const stamps: number[] = []
const MAX = Number(process.env.E2E_LOGINS_PER_MIN ?? 7)

export async function paceLogin() {
  for (;;) {
    const now = Date.now()
    while (stamps.length && now - stamps[0]! > 61_000) stamps.shift()
    if (stamps.length < MAX) break
    await new Promise((r) => setTimeout(r, 61_000 - (now - stamps[0]!) + 50))
  }
  stamps.push(Date.now())
}

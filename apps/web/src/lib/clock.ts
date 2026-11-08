// Jam server: countdown mengikuti deadline resmi server, bukan jam perangkat yang bisa meleset.
let skew = 0;
export function syncClock(serverTime: unknown, received = Date.now()): void {
    const parsed = typeof serverTime === 'string' ? Date.parse(serverTime) : NaN;
    if (!Number.isNaN(parsed)) skew = parsed - received;
}
export const now = (): number => Date.now() + skew;

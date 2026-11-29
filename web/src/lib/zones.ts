/**
 * Wall-clock times in a named time zone, and the instants they are. A
 * period is authored as a date and time in a zone the person names, with
 * its offset made explicit by the conversion; the service stores the
 * instant (docs/domain-model.md §6).
 */

const pattern = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/;

/** wallIn is an instant's wall-clock time in a zone, to the minute, as a datetime-local input holds it. */
export function wallIn(at: Date, zone: string): string {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: zone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).formatToParts(at);
  const p = (t: string) => parts.find((x) => x.type === t)?.value ?? "";
  return `${p("year")}-${p("month")}-${p("day")}T${p("hour")}:${p("minute")}`;
}

/** wallOf is an instant's wall-clock time in UTC. */
export function wallOf(at: Date): string {
  return wallIn(at, "UTC");
}

/**
 * instantOf is the instant a wall-clock time ("2026-11-01T09:30") is in a
 * zone. Where clocks fall back and the time happens twice, it is the
 * earlier instant; where clocks spring forward and the time never happens,
 * or the text is not a time, it is undefined, so nothing is guessed.
 */
export function instantOf(wall: string, zone: string): Date | undefined {
  const m = pattern.exec(wall);
  if (!m) return undefined;
  const [, y, mo, d, h, mi] = m.map(Number) as [number, number, number, number, number, number];
  const guess = Date.UTC(y, mo - 1, d, h, mi);
  // The zone's offset half a day either side covers any clock change near
  // the time; each candidate is kept only if it reads back as the wall time.
  const offset = (at: number) => Date.parse(`${wallIn(new Date(at), zone)}:00Z`) - Math.floor(at / 60_000) * 60_000;
  const candidates = [guess - offset(guess - 43_200_000), guess - offset(guess + 43_200_000)].filter((at) => wallIn(new Date(at), zone) === wall);
  return candidates.length === 0 ? undefined : new Date(Math.min(...candidates));
}

/** zones are the time zones a period can be authored in: UTC, this browser's, then every one the browser knows. */
export function zones(): string[] {
  const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const all = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : [];
  return [...new Set(["UTC", here, ...all])];
}

// seatOf picks the membership that names a councilor's council seat. The API
// lists memberships oldest first, and someone can hold several seats over
// time on one council (Metro's Juan Carlos González was District 4
// councilor, then council president), so prefer the current seat, then the
// latest. Committee memberships (other bodies) never name the seat.
export function seatOf(c) {
  const ms = c?.memberships ?? [];
  if (!ms.length) return undefined;
  const council = ms.filter((m) => m.bodySlug === ms[0].bodySlug);
  const current = council.filter((m) => !m.end);
  const pool = current.length ? current : council;
  return pool.reduce((a, b) => ((b.start ?? '') > (a.start ?? '') ? b : a));
}

// isCurrent is true when the councilor holds their seat today.
export function isCurrent(c) {
  const s = seatOf(c);
  return !!s && !s.end;
}

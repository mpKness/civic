const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

// formatDate turns YYYY-MM-DD into "Nov 12, 2026" without time zone shifts.
export function formatDate(s) {
  if (!s) return '';
  const [y, m, d] = s.split('-').map(Number);
  if (!y || !m || !d) return s;
  return `${months[m - 1]} ${d}, ${y}`;
}

// human turns "passed_to_second_reading" into "Passed to second reading".
export function human(s) {
  if (!s) return '';
  const t = s.replaceAll('_', ' ');
  return t[0].toUpperCase() + t.slice(1);
}

export function today() {
  const d = new Date();
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

export function daysAgo(n) {
  const d = new Date();
  d.setDate(d.getDate() - n);
  const p = (x) => String(x).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

// monthsAgo is the calendar date n months before today, clamped to the
// month's last day (Mar 31 minus one month is Feb 28, not Mar 3).
export function monthsAgo(n) {
  const now = new Date();
  const d = new Date(now.getFullYear(), now.getMonth() - n, 1);
  const last = new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate();
  d.setDate(Math.min(now.getDate(), last));
  const p = (x) => String(x).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

// formatTime shows an RFC 3339 timestamp in the viewer's time zone.
export function formatTime(s) {
  if (!s) return '';
  return new Date(s).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
}

// duration between two RFC 3339 timestamps (end defaults to now), e.g. "4m 12s".
export function duration(start, end) {
  if (!start) return '';
  const ms = (end ? new Date(end) : new Date()) - new Date(start);
  const s = Math.max(0, Math.round(ms / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m ${sec}s`;
  return `${sec}s`;
}

// formatClock shows an RFC 3339 timestamp as a Portland wall-clock time,
// e.g. "9:30 AM": meetings happen in Portland whatever the viewer's zone.
export function formatClock(s) {
  if (!s) return '';
  return new Date(s).toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit', timeZone: 'America/Los_Angeles' });
}

// formatWeekday shows an RFC 3339 timestamp's Portland weekday, e.g. "Wednesday".
export function formatWeekday(s) {
  if (!s) return '';
  return new Date(s).toLocaleDateString('en-US', { weekday: 'long', timeZone: 'America/Los_Angeles' });
}

// siteOf names the site a link goes to, such as "portland.gov".
export function siteOf(url) {
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return 'the source';
  }
}

// What dates the stored data covers, shown so readers know the context of
// every count and list. Refreshed on navigation, so it catches up after a crawl.
import { getJSON } from './api.js';
import { formatDate } from './format.js';

export const coverage = $state({ data: null });

// council: the ?council= scope ('' for every council).
let seq = 0;
export function refreshCoverage(council = '') {
  const mine = ++seq;
  getJSON('/api/coverage', { council })
    .then((c) => mine === seq && (coverage.data = c))
    .catch(() => {});
}

// formatRange shows "Nov 1 – Dec 3, 2026", or with both years when they differ.
export function formatRange(r) {
  if (!r) return '';
  if (r.from === r.to) return formatDate(r.from);
  const [fy] = r.from.split('-');
  const [ty] = r.to.split('-');
  const from = formatDate(r.from);
  return `${fy === ty ? from.replace(/, \d{4}$/, '') : from} – ${formatDate(r.to)}`;
}

export function joinRanges(rs) {
  const parts = rs.map(formatRange);
  return parts.length <= 1 ? parts.join('') : parts.slice(0, -1).join(', ') + ' and ' + parts.at(-1);
}

// summary is one plain sentence about the covered range, or '' when the
// database is empty.
export function summary(c) {
  if (!c) return '';
  if (c.complete.length) return `Crawled meetings ${joinRanges(c.complete)}`;
  if (c.activity) return `Documents last acted on ${formatRange(c.activity)} (no crawl range recorded)`;
  return '';
}

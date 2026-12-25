// Followed searches: a visitor's own saved searches, kept only in this
// browser (localStorage). Nothing is sent to the server except the search
// itself when checking for new matches, so there is no account and nothing
// to sign up for. Each follow remembers a cursor from /api/search/new; any
// matching document added after it counts as new.
import { getJSON } from './api.js';

const KEY = 'civic.follows';

// Filters that make up a search, in a fixed order so the same search always
// gets the same key.
export const SEARCH_PARAMS = ['q', 'status', 'type', 'area', 'since', 'until', 'view', 'topic'];

export const follows = $state({ list: load(), counts: {} });

function load() {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '[]');
    return Array.isArray(v) ? v.filter((f) => f && typeof f.key === 'string') : [];
  } catch {
    return [];
  }
}

function save() {
  try {
    localStorage.setItem(KEY, JSON.stringify(follows.list));
  } catch {
    // Storage may be off; follows last until the page closes.
  }
}

// searchKey is the canonical query string for filters (an object with
// SEARCH_PARAMS keys) in a council scope ('' = every council).
export function searchKey(filters, council = '') {
  const p = new URLSearchParams();
  for (const k of SEARCH_PARAMS) {
    const v = String(filters[k] ?? '').trim();
    if (v) p.set(k, v);
  }
  if (council) p.set('council', council);
  return p.toString();
}

// hrefOf is the Documents page for a follow.
export const hrefOf = (f) => '/documents?' + f.key;

export const findFollow = (key) => follows.list.find((f) => f.key === key);

// follow saves a search. latest is the cursor of the newest match now, so
// only later documents count as new.
export async function follow(key, label) {
  if (findFollow(key)) return;
  const entry = { key, label: label || 'Saved search', latest: 0, savedAt: new Date().toISOString() };
  follows.list = [...follows.list, entry];
  save();
  try {
    const r = await getJSON('/api/search/new?' + key);
    markSeen(key, r.latest);
  } catch {
    // Without a cursor the next check sets one.
  }
}

export function unfollow(key) {
  follows.list = follows.list.filter((f) => f.key !== key);
  delete follows.counts[key];
  save();
}

export function rename(key, label) {
  follows.list = follows.list.map((f) => (f.key === key ? { ...f, label: label.trim() || f.label } : f));
  save();
}

// markSeen moves a follow's cursor, so what it has now is no longer new.
export function markSeen(key, latest) {
  if (!latest) return;
  follows.list = follows.list.map((f) => (f.key === key ? { ...f, latest: Math.max(f.latest || 0, latest) } : f));
  follows.counts[key] = { count: 0, new: [], latest };
  save();
}

// check asks how many documents match each follow since it was last seen.
// Results land in follows.counts[key] = { count, new: [{number, council}], latest }.
export async function checkAll() {
  await Promise.all(
    follows.list.map(async (f) => {
      try {
        const r = await getJSON('/api/search/new?' + f.key, { after: f.latest || '' });
        if (!f.latest) markSeen(f.key, r.latest);
        else follows.counts[f.key] = r;
      } catch {
        // Leave the count unknown.
      }
    }),
  );
}

// describe makes a short label for filters, e.g. "bike lanes · Passed".
export function describe(filters) {
  const parts = [];
  if (filters.q) parts.push(`“${filters.q.trim()}”`);
  if (filters.topic) parts.push(filters.topic[0].toUpperCase() + filters.topic.slice(1));
  if (filters.view) parts.push({ upcoming: 'Coming up', close: 'Close votes', emergency: 'Emergency' }[filters.view] ?? filters.view);
  if (filters.status) parts.push(filters.status[0].toUpperCase() + filters.status.slice(1));
  if (filters.type) parts.push(filters.type);
  if (filters.area) parts.push(filters.area.split(':').slice(1).join(':'));
  if (filters.since || filters.until) parts.push(`${filters.since || '…'} to ${filters.until || 'now'}`);
  return parts.join(' · ') || 'All documents';
}

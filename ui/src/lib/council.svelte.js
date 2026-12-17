// Which council the list pages show. civic can follow several councils
// (Portland City Council, Metro Council); the switcher under the menu sets
// this, and pages pass council.slug to the API as ?council=.
//
// The choice is kept in localStorage, and a ?council=<slug> link selects it,
// so a shared link opens on the same council.
import { getJSON } from './api.js';
import { onQuery } from './router.svelte.js';

const KEY = 'civic.council';

export const council = $state({
  list: [], // GET /api/councils
  slug: initial(), // selected council's body slug; '' until known
  ready: false, // list loaded (or failed), so slug is safe to send
  all: false, // "All councils", offered on Meetings and Documents only
});

function initial() {
  const fromURL = new URLSearchParams(location.search).get('council');
  if (fromURL) return fromURL;
  try {
    return localStorage.getItem(KEY) ?? '';
  } catch {
    return '';
  }
}

// refreshCouncils reloads the list. It runs on every page change, so a
// council whose first crawl finished after the page opened shows up
// without a reload.
export function refreshCouncils() {
  return getJSON('/api/councils')
    .then((r) => {
      const list = r.councils ?? [];
      if (JSON.stringify(list) !== JSON.stringify(council.list)) council.list = list;
      if (!list.some((c) => c.slug === council.slug)) council.slug = list[0]?.slug ?? '';
      remember(council.slug);
    })
    .catch(() => {
      if (!council.ready) council.slug = '';
    })
    .finally(() => (council.ready = true));
}
refreshCouncils();

// A link with ?council=<slug> (such as "See the whole council's grid")
// switches to that council.
onQuery((q) => {
  const slug = q.get('council');
  if (slug && (!council.ready || council.list.some((c) => c.slug === slug))) selectCouncil(slug);
});

export function selectCouncil(slug) {
  if (slug === '') {
    council.all = true;
    return;
  }
  council.all = false;
  council.slug = slug;
  remember(slug);
}

// scope is the ?council= value for a page: '' (every council) when the page
// offers "All councils" and it is picked, otherwise the selected council.
export function scope(allowAll = false) {
  return allowAll && council.all ? '' : council.slug;
}

// many is true when there is more than one council to tell apart.
export function many() {
  return council.list.length > 1;
}

function remember(slug) {
  try {
    if (slug) localStorage.setItem(KEY, slug);
  } catch {
    // Private windows may refuse storage; the choice then lasts this page.
  }
}

// current is the selected council's entry, or null.
export function current() {
  return council.list.find((c) => c.slug === council.slug) ?? null;
}

// councilName is the selected council's full name, for headings
// ("Portland City Council", "Metro Council").
export function councilName(c = current()) {
  if (!c) return 'Portland City Council';
  const place = shortPlace(c.jurisdiction);
  return c.name.startsWith(place) ? c.name : `${place} ${c.name}`;
}

// shortPlace turns "City of Portland, Oregon" into "Portland".
export function shortPlace(j) {
  return j.replace(/^City of /, '').replace(/,.*$/, '').replace(/ \(.*\)$/, '');
}

// councilFor names the council an adapter (crawl source) feeds.
export function councilFor(adapter) {
  return council.list.find((c) => c.adapters.includes(adapter)) ?? null;
}

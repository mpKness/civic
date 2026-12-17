// A small History API router: the Go server returns index.html for any
// non-file path, so deep links like /documents/2026-312 work on reload.

export const route = $state({ path: location.pathname, query: new URLSearchParams(location.search) });

// Functions called with the new query on every navigation, before views
// see it (the council switcher reads ?council= this way).
const listeners = [];
export function onQuery(fn) {
  listeners.push(fn);
}

function sync() {
  const query = new URLSearchParams(location.search);
  for (const fn of listeners) fn(query);
  route.path = location.pathname;
  route.query = query;
}

export function navigate(href, { replace = false } = {}) {
  const url = new URL(href, location.href);
  if (url.pathname + url.search === location.pathname + location.search) return;
  history[replace ? 'replaceState' : 'pushState']({}, '', url);
  sync();
  if (!replace) window.scrollTo(0, 0);
}

addEventListener('popstate', sync);

// Handle clicks on same-origin links without a full page load.
addEventListener('click', (e) => {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = e.target.closest?.('a');
  if (!a || a.target || a.hasAttribute('download') || a.origin !== location.origin) return;
  if (a.pathname.startsWith('/api/')) return;
  e.preventDefault();
  navigate(a.href);
});

<script>
  import { getJSON } from '../lib/api.js';
  import { formatDate, human } from '../lib/format.js';

  let list = $state(null);
  let error = $state('');

  getJSON('/api/councilors')
    .then((r) => (list = r.councilors))
    .catch((e) => (error = e.message));

  // The first membership names the seat; others (committees) are listed by name.
  function seat(c) {
    const m = c.memberships[0];
    if (!m) return '';
    const parts = [human(m.role)];
    if (m.district) parts.push(`District ${m.district}`);
    return parts.join(' · ');
  }

  function term(m) {
    if (!m?.start) return '';
    return m.end ? `${formatDate(m.start)} to ${formatDate(m.end)}` : `Since ${formatDate(m.start)}`;
  }

  // Group by district so members of one district sit together; seats with no
  // district (such as the mayor) come last.
  let groups = $derived.by(() => {
    if (!list) return [];
    const by = new Map();
    for (const c of list) {
      const d = c.memberships[0]?.district || '';
      if (!by.has(d)) by.set(d, []);
      by.get(d).push(c);
    }
    return [...by.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b, undefined, { numeric: true })));
  });
</script>

<h1 class="text-2xl font-semibold tracking-tight">Councilors</h1>
<p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Everyone in the roster, with the roll call votes recorded for them.</p>

{#if error}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">Couldn't load councilors: {error}</div>
{:else if !list}
  <div class="mt-5 grid animate-pulse gap-3 sm:grid-cols-2 lg:grid-cols-3">
    {#each Array(6) as _, i (i)}<div class="h-24 rounded-xl bg-slate-200 dark:bg-slate-800"></div>{/each}
  </div>
{:else if list.length === 0}
  <div class="card mt-5 p-10 text-center">
    <p class="font-medium">No councilors yet.</p>
    <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">The roster is loaded the first time a crawl or fetch runs.</p>
  </div>
{:else}
  {#each groups as [district, members] (district)}
    <h2 class="label mt-6">{district ? `District ${district}` : 'Other seats'}</h2>
    <ul class="mt-2 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      {#each members as c (c.slug)}
        <li>
          <a href="/councilors/{c.slug}" class="card group block h-full p-4 text-inherit hover:no-underline hover:ring-2 hover:ring-sky-500/40">
            <p class="font-semibold group-hover:text-sky-700 dark:group-hover:text-sky-400">{c.name}</p>
            <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">{seat(c)}</p>
            <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">
              {term(c.memberships[0])}{c.votes ? ` · ${c.votes} roll call ${c.votes === 1 ? 'vote' : 'votes'}` : ''}
            </p>
          </a>
        </li>
      {/each}
    </ul>
  {/each}
{/if}

<script>
  // "Find my district": asks the browser for the visitor's location (only
  // when they press the button), sends it once to this server's own
  // boundary lookup, and shows their council district, neighborhood and so
  // on. Nothing is saved on the server; the result (not the coordinates) is
  // kept in this tab's sessionStorage so it survives moving between pages.
  import { getJSON } from './api.js';
  import { config } from './config.svelte.js';
  import { formatDate } from './format.js';
  import { seatOf, isCurrent } from './seat.js';

  // councilors: the /api/councilors list, to name the visitor's councilors.
  // layer: the boundary layer holding this council's districts
  //   (council_district for Portland, metro_district for Metro).
  // district (bindable): the visitor's council district, for the page to highlight.
  let { councilors = [], layer = 'council_district', district = $bindable('') } = $props();
  let metro = $derived(layer === 'metro_district');

  const KEY = 'civic.myArea';

  let info = $state(null); // GET /api/locate: available, layers, fetchedAt
  let result = $state(load());
  let busy = $state(false);
  let error = $state('');

  getJSON('/api/locate')
    .then((r) => (info = r))
    .catch(() => (info = { available: false }));

  function load() {
    try {
      return JSON.parse(sessionStorage.getItem(KEY)) ?? null;
    } catch {
      return null;
    }
  }

  let council = $derived(result?.areas.find((a) => a.layer === layer) ?? null);
  let others = $derived(result?.areas.filter((a) => a.layer !== layer) ?? []);
  // Current members only: the roster also lists past councilors for the district.
  let mine = $derived(council ? councilors.filter((c) => isCurrent(c) && seatOf(c)?.district === council.name) : []);
  $effect(() => {
    district = council?.name ?? '';
  });

  const canAsk = typeof navigator !== 'undefined' && 'geolocation' in navigator;

  function position() {
    return new Promise((resolve, reject) =>
      navigator.geolocation.getCurrentPosition(resolve, reject, { enableHighAccuracy: false, timeout: 20000, maximumAge: 10 * 60 * 1000 }),
    );
  }

  async function find() {
    error = '';
    if (!window.isSecureContext) {
      error = 'Browsers only share location with sites on HTTPS (or localhost).';
      return;
    }
    busy = true;
    try {
      const pos = await position();
      // About 10 m is plenty to tell districts apart and says less about the visitor.
      const round = (x) => Math.round(x * 1e4) / 1e4;
      const r = await getJSON('/api/locate', { lat: round(pos.coords.latitude), lon: round(pos.coords.longitude) });
      result = { areas: r.areas, at: new Date().toISOString() };
      sessionStorage.setItem(KEY, JSON.stringify(result));
    } catch (e) {
      if (e?.code === 1) error = 'Location access was turned down. You can allow it for this site in your browser settings and try again.';
      else if (e?.code === 2) error = "Your device couldn't work out where it is right now.";
      else if (e?.code === 3) error = 'Finding your location took too long. Please try again.';
      else error = `Couldn't look up your area: ${e?.message ?? e}`;
    } finally {
      busy = false;
    }
  }

  function forget() {
    sessionStorage.removeItem(KEY);
    result = null;
    error = '';
  }

  let sources = $derived([...new Set((info?.layers ?? []).map((l) => l.attribution).filter(Boolean))]);
</script>

{#if info?.available}
  <section class="card mt-5 p-4" aria-labelledby="my-area">
    {#if !result}
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="max-w-xl">
          <h2 id="my-area" class="text-base font-semibold">Find your district</h2>
          <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">
            Your browser will ask whether to share your location. It's used once to look up your council district and neighborhood on this
            site, then forgotten: it isn't saved or sent to anyone else.
          </p>
        </div>
        <button class="btn-primary" onclick={find} disabled={busy || !canAsk}>
          {#if busy}Finding you…{:else}Use my location{/if}
        </button>
      </div>
      {#if !canAsk}
        <p class="mt-3 text-sm text-slate-500 dark:text-slate-400">This browser can't share its location.</p>
      {/if}
    {:else}
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 id="my-area" class="label">Your area</h2>
          {#if council}
            <p class="mt-1 text-lg font-semibold">You're in {metro ? 'Metro Council ' : ''}District {council.name}</p>
            {#if mine.length}
              <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">
                {mine.length === 1 ? 'Your councilor:' : 'Your councilors:'}
                {#each mine as c, i (c.slug)}{i ? (i === mine.length - 1 ? ' and ' : ', ') : ''}<a href="/councilors/{c.slug}">{c.name}</a>{/each}
              </p>
            {/if}
          {:else}
            {#if metro}
              <p class="mt-1 text-lg font-semibold">Outside Metro's council districts</p>
              <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">This location isn't in any of Metro's six districts, which cover the urban parts of Clackamas, Multnomah and Washington counties.</p>
            {:else}
              <p class="mt-1 text-lg font-semibold">Outside Portland's council districts</p>
              <p class="mt-0.5 text-sm text-slate-600 dark:text-slate-400">This location isn't in any of the City of Portland's four districts.</p>
            {/if}
          {/if}
        </div>
        <div class="flex gap-2">
          <button class="btn" onclick={find} disabled={busy}>{busy ? 'Finding you…' : 'Update'}</button>
          <button class="btn" onclick={forget}>Forget</button>
        </div>
      </div>
      {#if others.length}
        <dl class="mt-3 grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2 lg:grid-cols-3">
          {#each others as a, i (i)}
            <div>
              <dt class="text-xs text-slate-500 dark:text-slate-400">{a.label}</dt>
              <dd>
                {a.layer === 'metro_district' || a.layer === 'council_district' ? `District ${a.name}` : a.name}{#if a.extra?.councilor}<span class="text-slate-500 dark:text-slate-400">{' · '}{a.extra.councilor}</span>{/if}
              </dd>
            </div>
          {/each}
        </dl>
      {/if}
    {/if}
    {#if error}
      <p class="mt-3 text-sm text-rose-700 dark:text-rose-400" role="alert">{error}</p>
    {/if}
    <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">
      Boundaries from {sources.join(' and ')}{info.fetchedAt ? `, downloaded ${formatDate(info.fetchedAt.slice(0, 10))}` : ''}. Areas near a boundary line may be
      approximate.
    </p>
  </section>
{:else if info && config.admin}
  <p class="mt-5 text-sm text-slate-500 dark:text-slate-400">
    Admin note: run <code>civic boundaries</code> to turn on "Find your district" for visitors.
  </p>
{/if}

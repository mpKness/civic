<script>
  // The council switcher in the strip under the menu: buttons on wider
  // screens, a menu on phones. Hidden while civic follows one council.
  import { council, selectCouncil, councilName, shortPlace } from './council.svelte.js';
  import { route, navigate } from './router.svelte.js';

  // allowAll: offer "All councils" (Meetings and Documents).
  let { allowAll = false } = $props();

  let value = $derived(allowAll && council.all ? '' : council.slug);
  let options = $derived([
    ...council.list.map((c) => ({ slug: c.slug, label: councilName(c), short: shortPlace(c.jurisdiction) })),
    ...(allowAll ? [{ slug: '', label: 'All councils', short: 'All' }] : []),
  ]);

  function pick(slug) {
    selectCouncil(slug);
    // Drop a ?council= link parameter (and filters that belong to the old
    // council, such as a committee) so the URL matches what is shown.
    if (route.query.has('council') || route.query.has('body')) {
      const q = new URLSearchParams(route.query);
      q.delete('council');
      q.delete('body');
      navigate(route.path + (q.size ? '?' + q : ''), { replace: true });
    }
  }
</script>

{#if council.list.length > 1}
  <div class="border-b border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-950">
    <div class="mx-auto flex max-w-6xl items-center gap-3 px-4 py-1.5">
      <span class="text-xs font-medium text-slate-500 dark:text-slate-400" id="council-label">Council</span>
      <div class="hidden rounded-lg border border-slate-300 p-0.5 text-sm sm:inline-flex dark:border-slate-700" role="group" aria-labelledby="council-label">
        {#each options as o (o.slug)}
          <button
            class="rounded-md px-2.5 py-1 {value === o.slug ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900' : 'text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'}"
            aria-pressed={value === o.slug}
            onclick={() => pick(o.slug)}>{o.label}</button
          >
        {/each}
      </div>
      <select class="input w-auto py-1 text-sm sm:hidden" aria-labelledby="council-label" {value} onchange={(e) => pick(e.currentTarget.value)}>
        {#each options as o (o.slug)}
          <option value={o.slug}>{o.label}</option>
        {/each}
      </select>
    </div>
  </div>
{/if}

<script>
  // The motions, roll calls and notes recorded for one appearance of a
  // document, shared by the document history and the meeting page.
  import { human } from './format.js';
  import RollCall from './RollCall.svelte';
  import PersonName from './PersonName.svelte';

  let { e } = $props();
</script>

{#each e.motions as m, i (i)}
  <div class="mt-3 space-y-2">
    <p class="text-sm text-slate-700 dark:text-slate-300">{m.text}</p>
    <p class="text-xs text-slate-500 dark:text-slate-400">
      Moved by {#if m.mover}<PersonName n={m.mover} />{:else}not recorded{/if}, seconded by {#if m.seconder}<PersonName n={m.seconder} />{:else}not recorded{/if}{m.result ? ` · ${human(m.result)}` : ''}
    </p>
    {#each m.rollCalls as rc, j (j)}<RollCall {rc} />{/each}
  </div>
{/each}
{#each e.rollCalls as rc, j (j)}
  <div class="mt-3"><RollCall {rc} /></div>
{/each}
{#if e.notes.length}
  <ul class="mt-2 space-y-0.5 text-sm text-slate-600 dark:text-slate-400">
    {#each e.notes as n, k (k)}<li>{n}</li>{/each}
  </ul>
{/if}

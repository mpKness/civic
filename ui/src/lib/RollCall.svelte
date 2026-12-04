<script>
  import { human } from './format.js';
  let { rc } = $props();

  const tone = {
    yes: 'text-emerald-700 dark:text-emerald-400',
    no: 'text-rose-700 dark:text-rose-400',
  };
  let total = $derived(rc.groups.reduce((n, g) => n + g.names.length, 0));
</script>

<div class="rounded-lg border border-slate-200 bg-slate-50/60 p-3 dark:border-slate-800 dark:bg-slate-950/40">
  <div class="flex flex-wrap items-baseline justify-between gap-2">
    <p class="text-sm font-medium">{rc.question || 'Roll call'}</p>
    {#if rc.result}
      <span class="text-xs font-semibold tracking-wide uppercase {rc.result === 'passed' ? 'text-emerald-700 dark:text-emerald-400' : rc.result === 'failed' ? 'text-rose-700 dark:text-rose-400' : 'text-slate-500'}">{human(rc.result)}</span>
    {/if}
  </div>
  {#if total > 0}
    <div class="mt-2 flex h-1.5 overflow-hidden rounded-full bg-slate-200 dark:bg-slate-800" aria-hidden="true">
      {#each rc.groups as g (g.label)}
        <div style="width: {(100 * g.names.length) / total}%" class={g.value === 'yes' ? 'bg-emerald-500' : g.value === 'no' ? 'bg-rose-500' : 'bg-slate-400'}></div>
      {/each}
    </div>
  {/if}
  <dl class="mt-2 grid gap-1 text-sm">
    {#each rc.groups as g (g.label)}
      <div class="flex gap-2">
        <dt class="w-24 shrink-0 font-medium {tone[g.value] ?? 'text-slate-600 dark:text-slate-400'}">{g.label} ({g.names.length})</dt>
        <dd class="text-slate-700 dark:text-slate-300">
          {#each g.names as n, i}
            {#if i > 0}{', '}{/if}<span title={n.unresolved ? 'This name matched no one in the roster' : undefined} class={n.unresolved ? 'underline decoration-amber-500 decoration-dotted' : ''}>{n.name}</span>
          {/each}
        </dd>
      </div>
    {/each}
  </dl>
</div>

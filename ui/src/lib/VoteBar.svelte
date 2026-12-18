<script>
  // A thin yes / no / absent bar for one roll call, sized by seats.
  let { tally, label = true, class: cls = '' } = $props();
  let total = $derived(tally ? tally.yes + tally.no + tally.absent + tally.other : 0);
  const pct = (n) => (total ? (n / total) * 100 : 0) + '%';
  let text = $derived.by(() => {
    if (!tally) return '';
    const parts = [`${tally.yes} yes`, `${tally.no} no`];
    if (tally.absent) parts.push(`${tally.absent} absent`);
    if (tally.other) parts.push(`${tally.other} other`);
    return parts.join(' · ');
  });
</script>

{#if tally && total}
  <div class={cls}>
    <div class="flex h-1.5 overflow-hidden rounded-full bg-slate-200 dark:bg-slate-700" role="img" aria-label={text}>
      <span class="bg-emerald-500" style="width: {pct(tally.yes)}"></span>
      <span class="bg-rose-500" style="width: {pct(tally.no)}"></span>
      <span class="bg-slate-300 dark:bg-slate-600" style="width: {pct(tally.absent + tally.other)}"></span>
    </div>
    {#if label}<p class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">{text}</p>{/if}
  </div>
{/if}

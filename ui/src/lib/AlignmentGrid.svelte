<script>
  // A councilor-by-councilor grid of how often each pair voted the same way.
  // Darker cells mean more agreement. Rows and columns follow district order.
  let { data, split = true, highlight = '' } = $props();

  // Pairs with fewer shared votes than this are shown without a fill: one or
  // two votes say little.
  const FEW = 5;

  let grid = $derived(split ? data.alignment.split : data.alignment.all);
  // Only people with a few yes or no votes in range get a row: the mayor,
  // who votes only to break ties, would otherwise fill a row with noise.
  let rows = $derived(data.members.map((m, i) => ({ ...m, i })).filter((m) => m.yes + m.no >= FEW));

  function pct([agree, of]) {
    return of ? Math.round((100 * agree) / of) : null;
  }

  // One hue, light to dark, from 50% (a coin flip) to 100%. Below 50% stays lightest.
  function cellStyle(p, of) {
    if (p === null || of < FEW) return '';
    const t = Math.max(0, Math.min(1, (p - 50) / 50));
    return `background-color: rgb(14 165 233 / ${(0.08 + 0.82 * t).toFixed(2)}); color: ${t > 0.55 ? 'white' : 'inherit'}`;
  }

  function tip(a, b, cell) {
    if (!cell[1]) return `${a.name} and ${b.name} never both voted yes or no in ${split ? 'a split roll call' : 'the same roll call'}.`;
    const few = cell[1] < FEW ? ' Too few to say much.' : '';
    return `${a.name} and ${b.name} voted the same way in ${cell[0]} of ${cell[1]} ${split ? 'split ' : ''}roll calls (${pct(cell)}%).${few}`;
  }
</script>

<div class="min-w-0">
<div class="overflow-x-auto">
  <table class="table-fixed border-separate border-spacing-0.5 text-xs tabular-nums">
    <thead>
      <tr>
        <th class="sticky left-0 z-10 bg-white dark:bg-slate-900"></th>
        {#each rows as col (col.slug)}
          <th scope="col" class="w-10 min-w-10 pb-1 align-bottom font-medium text-slate-600 dark:text-slate-400">
            <!-- Vertical text stays inside its own column, so it can't spill past the grid. -->
            <span class="mx-auto block rotate-180 whitespace-nowrap [writing-mode:vertical-rl] {col.slug === highlight ? 'font-semibold text-slate-900 dark:text-white' : ''}">{col.short}</span>
          </th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each rows as row, r (row.slug)}
        <tr class={r > 0 && rows[r - 1].district !== row.district ? 'border-t' : ''}>
          <th scope="row" class="sticky left-0 z-10 bg-white pr-2 text-left dark:bg-slate-900 font-medium whitespace-nowrap {row.slug === highlight ? 'text-slate-900 dark:text-white' : 'text-slate-600 dark:text-slate-400'}">
            <a href="/councilors/{row.slug}" class="text-inherit">{row.short}</a>
            <span class="ml-1 text-slate-400 dark:text-slate-500">{row.district ? `D${row.district}` : ''}</span>
          </th>
          {#each rows as col (col.slug)}
            {@const cell = grid[row.i][col.i]}
            {#if row.i === col.i}
              <td class="h-9 w-10 min-w-10 rounded bg-slate-100 dark:bg-slate-800" aria-hidden="true"></td>
            {:else}
              <td
                class="h-9 w-10 min-w-10 rounded text-center {cell[1] >= FEW ? '' : 'text-slate-400 dark:text-slate-500'} {row.slug === highlight || col.slug === highlight ? 'ring-1 ring-slate-400/60' : ''}"
                style={cellStyle(pct(cell), cell[1])}
                title={tip(row, col, cell)}
              >{pct(cell) ?? '–'}</td>
            {/if}
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
<p class="mt-2 max-w-2xl text-xs text-slate-500 dark:text-slate-400">Darker means they voted alike more often; 50% or less is lightest. Gray numbers rest on fewer than {FEW} shared votes. Hover a cell for the counts. Anyone with fewer than {FEW} yes or no votes in this range, such as the mayor, who votes only to break ties, isn't shown.</p>
</div>

<script>
  // A passage of page text around the search words. The server marks the
  // words with \u0002 … \u0003; they become <mark> here without any HTML
  // parsing, so page text can never inject markup.
  let { text = '', class: cls = '' } = $props();
  let parts = $derived.by(() => {
    const out = [];
    for (const chunk of text.split('\u0002')) {
      const i = chunk.indexOf('\u0003');
      if (i < 0) out.push({ t: chunk, hit: false });
      else out.push({ t: chunk.slice(0, i), hit: true }, { t: chunk.slice(i + 1), hit: false });
    }
    return out.filter((p) => p.t);
  });
</script>

{#if text}
  <p class="text-xs leading-relaxed text-slate-600 dark:text-slate-400 {cls}">
    {#each parts as p, i (i)}{#if p.hit}<mark class="rounded-sm bg-amber-100 px-0.5 text-slate-900 dark:bg-amber-500/25 dark:text-amber-100">{p.t}</mark>{:else}{p.t}{/if}{/each}
  </p>
{/if}

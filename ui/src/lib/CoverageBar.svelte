<script>
  import { coverage, summary, joinRanges } from './coverage.svelte.js';
  import { formatDate } from './format.js';
  import { config } from './config.svelte.js';

  let c = $derived(coverage.data);
  let text = $derived(summary(c));
  let when = $derived(c?.lastCrawled || c?.lastFetched);
</script>

{#if text}
  <div class="border-b border-slate-200 bg-slate-50 text-xs text-slate-600 dark:border-slate-800 dark:bg-slate-900/60 dark:text-slate-400">
    <div class="mx-auto flex max-w-6xl flex-wrap items-center gap-x-3 gap-y-0.5 px-4 py-1.5">
      <span><span class="font-medium text-slate-700 dark:text-slate-300">{text}</span>{#if when}{' · '}last {c.lastCrawled ? 'crawled' : 'fetched'} {formatDate(when.slice(0, 10))}{/if}</span>
      {#if c.gaps.length}
        <span class="text-amber-700 dark:text-amber-400">Not crawled: {joinRanges(c.gaps)}</span>
      {/if}
      {#if c.partial.length}
        <span class="text-amber-700 dark:text-amber-400" title="A crawl of these dates stopped early or had a document limit, so some documents may be missing.">Partly crawled: {joinRanges(c.partial)}</span>
      {/if}
      {#if config.admin}<a href="/crawls" class="ml-auto hidden sm:inline">Crawls</a>{/if}
    </div>
  </div>
{/if}

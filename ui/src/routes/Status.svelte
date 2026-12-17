<script>
  import { onDestroy } from 'svelte';
  import { getJSON } from '../lib/api.js';
  import { formatDate, formatTime, duration, human } from '../lib/format.js';

  let s = $state(null);
  let loadError = $state('');
  let loadedAt = $state(null);
  let now = $state(Date.now());

  async function load() {
    try {
      s = await getJSON('/api/status');
      loadError = '';
      loadedAt = Date.now();
    } catch (e) {
      loadError = e.message;
    }
  }
  load();
  const poll = setInterval(load, 30000);
  const clock = setInterval(() => (now = Date.now()), 30000);
  onDestroy(() => {
    clearInterval(poll);
    clearInterval(clock);
  });

  function bytes(n) {
    if (n == null) return '–';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
  }
  function num(n) {
    return (n ?? 0).toLocaleString();
  }
  // age turns an RFC 3339 time into "3 days ago" / "2 hours ago".
  function age(t) {
    if (!t) return '';
    const sec = Math.max(0, (now - new Date(t)) / 1000);
    if (sec < 90) return 'just now';
    const units = [['day', 86400], ['hour', 3600], ['minute', 60]];
    for (const [u, n] of units) {
      if (sec >= n) {
        const v = Math.floor(sec / n);
        return `${v} ${u}${v === 1 ? '' : 's'} ago`;
      }
    }
    return 'just now';
  }
  function uptime(t) {
    if (!t) return '';
    const sec = Math.max(0, (now - new Date(t)) / 1000);
    const d = Math.floor(sec / 86400);
    return d ? `${d}d ${Math.floor((sec % 86400) / 3600)}h` : duration(t);
  }

  const runTone = {
    running: 'bg-sky-100 text-sky-800 ring-sky-600/20 dark:bg-sky-500/10 dark:text-sky-300',
    succeeded: 'bg-emerald-100 text-emerald-800 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-300',
    with_errors: 'bg-orange-100 text-orange-800 ring-orange-600/30 dark:bg-orange-500/10 dark:text-orange-300',
    failed: 'bg-rose-100 text-rose-800 ring-rose-600/20 dark:bg-rose-500/10 dark:text-rose-300',
    cancelled: 'bg-amber-100 text-amber-800 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300',
    interrupted: 'bg-amber-100 text-amber-800 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300',
  };

  let warnings = $derived(s ? s.attention.filter((a) => a.level === 'warn').length : 0);
  let crawlRange = (r) => (r.until ? `${formatDate(r.since)} to ${formatDate(r.until)}` : `since ${formatDate(r.since)}`);

  let counts = $derived(
    s
      ? [
          ['Documents', s.counts.documents, '/documents'],
          ['Meetings', s.counts.meetings, '/meetings'],
          ['Agenda items', s.counts.agendaItems],
          ['Roll calls', s.counts.rollCalls],
          ['Votes', s.counts.votes],
          ['Testimony', s.counts.testimony],
          ['Catalog entries', s.counts.catalog],
          ['Document links', s.counts.links],
          ['Issues', s.counts.issues, '/issues'],
          ['People', s.counts.people, '/councilors'],
          ['Pages fetched', s.counts.pages],
          ['Crawls', s.counts.crawls, '/crawls'],
        ]
      : [],
  );

  let rawKinds = $derived(
    s
      ? [
          ['Web pages', s.storage.rawByKind.pages],
          ['Attached files (PDFs)', s.storage.rawByKind.files],
          ['Other', s.storage.rawByKind.other],
        ].filter(([, u]) => u && u.count)
      : [],
  );
  let diskUsed = $derived(s?.storage.disk ? 100 - Math.round((s.storage.disk.freeBytes * 100) / s.storage.disk.totalBytes) : null);
  let pendingTotal = $derived(s ? s.pending.links + s.pending.issues + s.pending.issueDocuments + (s.pending.areas ?? 0) : 0);
</script>

<div class="flex flex-wrap items-end justify-between gap-3">
  <div>
    <h1 class="text-2xl font-semibold tracking-tight">Status</h1>
    <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">How the app, its crawls and its storage are doing.</p>
  </div>
  {#if s}
    <div class="flex items-center gap-3 text-xs text-slate-500 dark:text-slate-400">
      <span>Updated {loadedAt ? age(new Date(loadedAt).toISOString()) : ''} · refreshes every 30 seconds</span>
      <span
        class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-sm font-medium ring-1 ring-inset {s.status === 'ok'
          ? 'bg-emerald-100 text-emerald-800 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-300'
          : 'bg-amber-100 text-amber-800 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300'}"
      >
        <span class="size-2 rounded-full {s.status === 'ok' ? 'bg-emerald-500' : 'bg-amber-500'}"></span>
        {s.status === 'ok' ? 'All good' : `${warnings} ${warnings === 1 ? 'thing needs' : 'things need'} attention`}
      </span>
    </div>
  {/if}
</div>

{#if loadError}
  <div class="mt-5 rounded-lg border border-rose-200 bg-rose-50 p-4 text-sm text-rose-800 dark:border-rose-900 dark:bg-rose-950/40 dark:text-rose-300">
    Couldn't load the status: {loadError}
  </div>
{/if}

{#if s}
  {#if s.attention.length}
    <section class="card mt-5 divide-y divide-slate-100 dark:divide-slate-800" aria-label="Needs attention">
      {#each s.attention as a, i (i)}
        <div class="flex items-start gap-3 px-4 py-3 text-sm">
          {#if a.level === 'warn'}
            <svg viewBox="0 0 20 20" class="mt-0.5 size-4 shrink-0 fill-amber-500" aria-label="Warning"><path d="M10 2 1 18h18L10 2zm-1 6h2v5H9V8zm0 6h2v2H9v-2z" /></svg>
          {:else}
            <svg viewBox="0 0 20 20" class="mt-0.5 size-4 shrink-0 fill-sky-500" aria-label="Note"><path d="M10 1a9 9 0 1 0 0 18 9 9 0 0 0 0-18zm-1 4h2v2H9V5zm0 4h2v6H9V9z" /></svg>
          {/if}
          <span class="min-w-0 flex-1">{a.message}</span>
          {#if a.link}<a href={a.link} class="shrink-0 font-medium">Open</a>{/if}
        </div>
      {/each}
    </section>
  {/if}

  <div class="mt-5 grid gap-5 lg:grid-cols-3">
    <section class="card p-5">
      <h2 class="text-base font-semibold">Crawls</h2>
      {#if s.crawl.active}
        <p class="mt-3 flex items-center gap-2 text-sm">
          <span class="relative flex size-2.5 shrink-0">
            <span class="absolute inline-flex size-full animate-ping rounded-full bg-sky-400 opacity-75"></span>
            <span class="relative inline-flex size-2.5 rounded-full bg-sky-500"></span>
          </span>
          <span>Crawling {crawlRange(s.crawl.active)} · {num(s.crawl.active.counts.documents)} documents so far</span>
        </p>
      {/if}
      <dl class="mt-3 space-y-3 text-sm">
        <div>
          <dt class="label">Last crawl</dt>
          {#if s.crawl.last}
            <dd class="mt-1 flex flex-wrap items-center gap-2">
              <span class="rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset {runTone[s.crawl.last.status] ?? runTone.interrupted}">{human(s.crawl.last.status)}</span>
              <span>{age(s.crawl.last.finishedAt || s.crawl.last.startedAt)}</span>
            </dd>
            <dd class="mt-1 text-slate-600 dark:text-slate-400">
              {num(s.crawl.last.counts.documents)} documents, {num(s.crawl.last.counts.agendas)} agendas{s.crawl.last.counts.errors ? `, ${num(s.crawl.last.counts.errors)} ${s.crawl.last.counts.errors === 1 ? 'error' : 'errors'}` : ''} · meetings {crawlRange(s.crawl.last)}
            </dd>
          {:else}
            <dd class="mt-1 text-slate-500 dark:text-slate-400">None recorded yet</dd>
          {/if}
        </div>
        {#if s.crawl.lastSucceeded && s.crawl.lastSucceeded.id !== s.crawl.last?.id}
          <div>
            <dt class="label">Last successful</dt>
            <dd class="mt-1">{formatTime(s.crawl.lastSucceeded.finishedAt)} ({age(s.crawl.lastSucceeded.finishedAt)})</dd>
          </div>
        {/if}
        <div>
          <dt class="label">Crawled meeting dates</dt>
          <dd class="mt-1">
            {#if s.crawl.complete.length}
              {formatDate(s.crawl.complete[0].from)} to {formatDate(s.crawl.complete[s.crawl.complete.length - 1].to)}{#if s.crawl.gaps.length}<span class="text-amber-700 dark:text-amber-400">, with {s.crawl.gaps.length} {s.crawl.gaps.length === 1 ? 'gap' : 'gaps'}</span>{/if}
            {:else}
              <span class="text-slate-500 dark:text-slate-400">No complete crawl yet</span>
            {/if}
          </dd>
        </div>
      </dl>
      <a href="/crawls" class="mt-4 inline-block text-sm font-medium">Crawl history</a>
    </section>

    <section class="card p-5">
      <h2 class="text-base font-semibold">Storage</h2>
      <dl class="mt-3 space-y-3 text-sm">
        <div class="flex items-baseline justify-between gap-3">
          <dt>Database</dt>
          <dd class="font-medium tabular-nums">{bytes(s.storage.databaseBytes)}</dd>
        </div>
        <div>
          <div class="flex items-baseline justify-between gap-3">
            <dt>Raw page store</dt>
            <dd class="font-medium tabular-nums">{s.storage.raw ? bytes(s.storage.raw.bytes) : '–'}</dd>
          </div>
          {#if rawKinds.length}
            <ul class="mt-1 space-y-0.5 text-xs text-slate-600 dark:text-slate-400">
              {#each rawKinds as [label, u] (label)}
                <li class="flex justify-between gap-3"><span>{label} · {num(u.count)}</span><span class="tabular-nums">{bytes(u.bytes)}</span></li>
              {/each}
            </ul>
          {/if}
        </div>
        {#if s.storage.disk}
          <div>
            <div class="flex items-baseline justify-between gap-3">
              <dt>Data volume</dt>
              <dd class="tabular-nums">{bytes(s.storage.disk.freeBytes)} free of {bytes(s.storage.disk.totalBytes)}</dd>
            </div>
            <div class="mt-1.5 h-2 overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800" role="meter" aria-valuemin="0" aria-valuemax="100" aria-valuenow={diskUsed} aria-label="Data volume used">
              <div class="h-full rounded-full {diskUsed >= 90 ? 'bg-rose-500' : diskUsed >= 75 ? 'bg-amber-500' : 'bg-sky-500'}" style="width: {diskUsed}%"></div>
            </div>
          </div>
        {/if}
      </dl>
      {#if s.storage.dataDir}
        <p class="mt-4 text-xs text-slate-500 dark:text-slate-400">Data in <code>{s.storage.dataDir}</code>. Disk use is counted at most once a minute.</p>
      {/if}
    </section>

    <section class="card p-5">
      <h2 class="text-base font-semibold">App</h2>
      <dl class="mt-3 space-y-2 text-sm">
        <div class="flex justify-between gap-3">
          <dt>Version</dt>
          <dd class="font-mono text-xs">{s.build.version || 'dev'}</dd>
        </div>
        {#if s.build.commit}
          <div class="flex justify-between gap-3">
            <dt>Commit</dt>
            <dd class="font-mono text-xs">{s.build.commit.slice(0, 12)}{s.build.modified ? ' (modified)' : ''}</dd>
          </div>
        {/if}
        <div class="flex justify-between gap-3">
          <dt>Running for</dt>
          <dd title={formatTime(s.startedAt)}>{uptime(s.startedAt)}</dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt>Controls</dt>
          <dd>{s.readOnly ? 'Read-only' : 'On (crawls can be started)'}</dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt>Database schema</dt>
          <dd class="font-mono text-xs">{s.migration.replace(/^migrations\//, '').replace(/\.sql$/, '')}</dd>
        </div>
        <div class="flex justify-between gap-3">
          <dt>Go</dt>
          <dd class="font-mono text-xs">{s.build.goVersion}</dd>
        </div>
      </dl>
      <p class="mt-4 text-xs text-slate-500 dark:text-slate-400">Health check for the host: <code>GET /healthz</code></p>
    </section>
  </div>

  <section class="mt-8">
    <h2 class="text-base font-semibold">What's stored</h2>
    <dl class="card mt-3 grid grid-cols-2 divide-slate-100 sm:grid-cols-4 lg:grid-cols-6 dark:divide-slate-800">
      {#each counts as [label, value, href] (label)}
        <div class="border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <dt class="label">{#if href}<a {href} class="text-inherit">{label}</a>{:else}{label}{/if}</dt>
          <dd class="mt-1 text-xl font-semibold tabular-nums">{num(value)}</dd>
        </div>
      {/each}
    </dl>
  </section>

  <div class="mt-8 grid gap-5 lg:grid-cols-3">
    <section class="card p-5">
      <h2 class="text-base font-semibold">Waiting for review</h2>
      <ul class="mt-3 space-y-2 text-sm">
        <li class="flex justify-between gap-3"><a href="/review?tab=links">Suggested document links</a><span class="font-medium tabular-nums">{num(s.pending.links)}</span></li>
        <li class="flex justify-between gap-3"><a href="/review">Suggested Issues</a><span class="font-medium tabular-nums">{num(s.pending.issues)}</span></li>
        <li class="flex justify-between gap-3"><a href="/review">Documents suggested for Issues</a><span class="font-medium tabular-nums">{num(s.pending.issueDocuments)}</span></li>
        <li class="flex justify-between gap-3"><a href="/review?tab=places">Suggested places</a><span class="font-medium tabular-nums">{num(s.pending.areas ?? 0)}</span></li>
      </ul>
      {#if pendingTotal === 0}<p class="mt-3 text-xs text-slate-500 dark:text-slate-400">Nothing waiting. New suggestions come from <code>civic links suggest</code>.</p>{/if}
    </section>

    <section class="card p-5">
      <h2 class="text-base font-semibold">Unmatched voter names</h2>
      {#if s.unmatchedVoters.length}
        <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">Names in roll calls that matched no one in the roster. Add them as aliases in the roster, then reparse.</p>
        <ul class="mt-3 flex flex-wrap gap-1.5 text-sm">
          {#each s.unmatchedVoters as v (v.name)}
            <li class="rounded-md bg-amber-50 px-2 py-0.5 text-amber-900 ring-1 ring-amber-600/20 ring-inset dark:bg-amber-500/10 dark:text-amber-200">{v.name} <span class="text-xs opacity-70">{num(v.count)}</span></li>
          {/each}
        </ul>
      {:else}
        <p class="mt-3 text-sm text-slate-600 dark:text-slate-400">Every vote matched a councilor.</p>
      {/if}
    </section>

    <section class="card p-5">
      <h2 class="text-base font-semibold">Testimony submitters</h2>
      <ul class="mt-3 space-y-2 text-sm">
        <li class="flex justify-between gap-3"><span>Organizations (named)</span><span class="font-medium tabular-nums">{num(s.testimony.organization)}</span></li>
        <li class="flex justify-between gap-3"><span>Officials (named)</span><span class="font-medium tabular-nums">{num(s.testimony.official)}</span></li>
        <li class="flex justify-between gap-3"><span>Individuals (withheld)</span><span class="font-medium tabular-nums">{num((s.testimony.individual ?? 0) + (s.testimony.unknown ?? 0))}</span></li>
      </ul>
      <p class="mt-3 text-xs text-slate-500 dark:text-slate-400">To check how names were classified, run <code>civic names</code> on the server. Names never appear here.</p>
    </section>
  </div>
{:else if !loadError}
  <p class="mt-5 text-sm text-slate-500 dark:text-slate-400">Loading…</p>
{/if}

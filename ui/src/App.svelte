<script>
  import { route } from './lib/router.svelte.js';
  import Documents from './routes/Documents.svelte';
  import Document from './routes/Document.svelte';
  import NotFound from './routes/NotFound.svelte';
  import Crawls from './routes/Crawls.svelte';
  import './lib/config.svelte.js';

  let page = $derived.by(() => {
    const p = route.path.replace(/\/+$/, '') || '/';
    if (p === '/' || p === '/documents') return { view: 'documents' };
    const m = p.match(/^\/documents\/([^/]+)$/);
    if (m) return { view: 'document', number: decodeURIComponent(m[1]) };
    if (p === '/crawls') return { view: 'crawls' };
    return { view: 'notfound' };
  });
</script>

<div class="min-h-screen">
  <header class="sticky top-0 z-10 border-b border-slate-200 bg-white/85 backdrop-blur dark:border-slate-800 dark:bg-slate-950/85">
    <div class="mx-auto flex h-14 max-w-6xl items-center gap-6 px-4">
      <a href="/documents" class="flex items-center gap-2 font-semibold text-slate-900 hover:no-underline dark:text-slate-100">
        <svg viewBox="0 0 32 32" class="size-7" aria-hidden="true">
          <rect width="32" height="32" rx="7" class="fill-slate-700 dark:fill-slate-200" />
          <path d="M8 13h16M10 13v9M16 13v9M22 13v9M7 24h18M16 6l9 5H7z" class="stroke-white dark:stroke-slate-900" stroke-width="2" fill="none" stroke-linejoin="round" />
        </svg>
        civic
      </a>
      <nav class="flex gap-1 text-sm">
        {#each [['/documents', 'Documents', page.view.startsWith('document')], ['/crawls', 'Crawls', page.view === 'crawls']] as [href, label, current] (href)}
          <a
            {href}
            aria-current={current ? 'page' : undefined}
            class="rounded-md px-3 py-1.5 font-medium hover:no-underline {current ? 'bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white' : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'}"
          >
            {label}
          </a>
        {/each}
      </nav>
      <span class="ml-auto hidden text-sm text-slate-500 sm:block dark:text-slate-400">Portland City Council</span>
    </div>
  </header>

  <main class="mx-auto max-w-6xl px-4 py-6 sm:py-8">
    {#if page.view === 'documents'}
      <Documents />
    {:else if page.view === 'document'}
      {#key page.number}
        <Document number={page.number} />
      {/key}
    {:else if page.view === 'crawls'}
      <Crawls />
    {:else}
      <NotFound />
    {/if}
  </main>
</div>

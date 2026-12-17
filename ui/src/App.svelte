<script>
  import { route } from './lib/router.svelte.js';
  import Documents from './routes/Documents.svelte';
  import Document from './routes/Document.svelte';
  import NotFound from './routes/NotFound.svelte';
  import Crawls from './routes/Crawls.svelte';
  import Meetings from './routes/Meetings.svelte';
  import Meeting from './routes/Meeting.svelte';
  import Councilors from './routes/Councilors.svelte';
  import Councilor from './routes/Councilor.svelte';
  import Issues from './routes/Issues.svelte';
  import Issue from './routes/Issue.svelte';
  import Review from './routes/Review.svelte';
  import Status from './routes/Status.svelte';
  import Login from './routes/Login.svelte';
  import { config, signOut } from './lib/config.svelte.js';
  import CoverageBar from './lib/CoverageBar.svelte';
  import { refreshCoverage } from './lib/coverage.svelte.js';
  import CouncilSwitcher from './lib/CouncilSwitcher.svelte';
  import { council, scope, councilName, refreshCouncils } from './lib/council.svelte.js';

  // Pages that can list every council at once.
  let allowAll = $derived(page.view === 'meetings' || page.view === 'documents');

  // Catch councils added by a crawl since the page opened.
  let firstRoute = true;
  $effect(() => {
    route.path;
    if (firstRoute) firstRoute = false;
    else refreshCouncils();
  });

  $effect(() => {
    route.path;
    const c = scope(allowAll);
    if (council.ready) refreshCoverage(c);
  });

  let title = $derived(allowAll && council.all ? 'All councils' : councilName());

  let page = $derived.by(() => {
    const p = route.path.replace(/\/+$/, '') || '/';
    if (p === '/' || p === '/documents') return { view: 'documents' };
    const m = p.match(/^\/documents\/([^/]+)$/);
    if (m) return { view: 'document', number: decodeURIComponent(m[1]) };
    if (p === '/crawls') return { view: 'crawls' };
    if (p === '/meetings') return { view: 'meetings' };
    const mt = p.match(/^\/meetings\/(\d{4}-\d{2}-\d{2})\/([^/]+)$/);
    if (mt) return { view: 'meeting', date: mt[1], body: decodeURIComponent(mt[2]) };
    if (p === '/issues') return { view: 'issues' };
    const is = p.match(/^\/issues\/([^/]+)$/);
    if (is) return { view: 'issue', slug: decodeURIComponent(is[1]) };
    if (p === '/review') return { view: 'review' };
    if (p === '/status') return { view: 'status' };
    if (p === '/login') return { view: 'login' };
    if (p === '/councilors') return { view: 'councilors' };
    const c = p.match(/^\/councilors\/([^/]+)$/);
    if (c) return { view: 'councilor', slug: decodeURIComponent(c[1]) };
    return { view: 'notfound' };
  });

  // Pages only the signed-in admin can use. The API refuses them too; the
  // UI just hides them from everyone else.
  const adminViews = { review: 'Review', crawls: 'Crawls', status: 'Status' };
  let needsSignIn = $derived(page.view in adminViews && config.loaded && !config.admin);

  let nav = $derived([
    ['/documents', 'Documents', page.view.startsWith('document')],
    ['/issues', 'Issues', page.view.startsWith('issue')],
    ['/meetings', 'Meetings', page.view.startsWith('meeting')],
    ['/councilors', 'Councilors', page.view.startsWith('councilor')],
    ...(config.admin
      ? [
          ['/review', 'Review', page.view === 'review'],
          ['/crawls', 'Crawls', page.view === 'crawls'],
          ['/status', 'Status', page.view === 'status'],
        ]
      : []),
  ]);

  let signingOut = $state(false);
  async function doSignOut() {
    signingOut = true;
    try {
      await signOut();
    } catch {
      signingOut = false;
    }
  }
</script>

<div class="min-h-screen">
  <header class="sticky top-0 z-10 border-b border-slate-200 bg-white/85 backdrop-blur dark:border-slate-800 dark:bg-slate-950/85">
    <div class="mx-auto flex h-14 max-w-6xl items-center gap-3 px-4 sm:gap-6">
      <a href="/documents" class="flex items-center gap-2 font-semibold text-slate-900 hover:no-underline dark:text-slate-100">
        <svg viewBox="0 0 32 32" class="size-7" aria-hidden="true">
          <rect width="32" height="32" rx="7" class="fill-slate-700 dark:fill-slate-200" />
          <path d="M8 13h16M10 13v9M16 13v9M22 13v9M7 24h18M16 6l9 5H7z" class="stroke-white dark:stroke-slate-900" stroke-width="2" fill="none" stroke-linejoin="round" />
        </svg>
        <span class="hidden sm:inline">civic</span>
      </a>
      <nav class="-mr-4 flex min-w-0 gap-0.5 overflow-x-auto pr-4 text-sm sm:mr-0 sm:gap-1 sm:pr-0">
        {#each nav as [href, label, current] (href)}
          <a
            {href}
            aria-current={current ? 'page' : undefined}
            class="shrink-0 rounded-md px-2 py-1.5 font-medium sm:px-3 hover:no-underline {current ? 'bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white' : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'}"
          >
            {label}
          </a>
        {/each}
      </nav>
      <!-- The admin sign-in is this title, on purpose: it looks like plain text. -->
      {#if config.loaded && config.loginEnabled && !config.admin && page.view !== 'login' && !needsSignIn}
        <a href={'/login?next=' + encodeURIComponent(route.path)} class="ml-auto hidden text-sm text-slate-500 hover:text-slate-500 hover:no-underline lg:block dark:text-slate-400 dark:hover:text-slate-400">{title}</a>
      {:else}
        <span class="ml-auto hidden text-sm text-slate-500 lg:block dark:text-slate-400">{title}</span>
      {/if}
      {#if config.admin}
        <button class="ml-auto shrink-0 rounded-md px-2 py-1.5 text-sm font-medium text-slate-600 hover:bg-slate-100 lg:ml-0 dark:text-slate-300 dark:hover:bg-slate-800" onclick={doSignOut} disabled={signingOut} title="Signed in as admin">
          Sign out
        </button>
      {/if}
    </div>
  </header>
  <CouncilSwitcher {allowAll} />
  <CoverageBar />

  <main class="mx-auto max-w-6xl px-4 py-6 sm:py-8">
    {#if needsSignIn}
      <Login next={route.path + (route.query.size ? '?' + route.query : '')} heading={adminViews[page.view] + ' is for the admin'} />
    {:else if page.view === 'login'}
      <Login next={route.query.get('next') ?? '/documents'} />
    {:else if page.view === 'documents'}
      <Documents />
    {:else if page.view === 'document'}
      {#key page.number}
        <Document number={page.number} />
      {/key}
    {:else if page.view === 'meetings'}
      <Meetings />
    {:else if page.view === 'meeting'}
      {#key page.date + page.body}
        <Meeting date={page.date} body={page.body} />
      {/key}
    {:else if page.view === 'issues'}
      <Issues />
    {:else if page.view === 'issue'}
      {#key page.slug}
        <Issue slug={page.slug} />
      {/key}
    {:else if page.view === 'review'}
      {#key route.query.toString()}
        <Review />
      {/key}
    {:else if page.view === 'councilors'}
      <Councilors />
    {:else if page.view === 'councilor'}
      {#key page.slug}
        <Councilor slug={page.slug} />
      {/key}
    {:else if page.view === 'crawls'}
      <Crawls />
    {:else if page.view === 'status'}
      <Status />
    {:else}
      <NotFound />
    {/if}
  </main>

</div>

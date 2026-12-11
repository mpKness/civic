<script>
  import { config, signIn } from '../lib/config.svelte.js';

  // next: where to go after signing in. heading: shown on admin pages that
  // need a sign-in first.
  let { next = '/documents', heading = 'Admin sign-in' } = $props();

  let password = $state('');
  let busy = $state(false);
  let error = $state('');

  async function submit(e) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      await signIn(password, next);
    } catch (err) {
      error = err.status === 401 ? 'That password is not right.' : err.message;
      password = '';
      busy = false;
    }
  }
</script>

<div class="card mx-auto mt-4 max-w-sm p-6 sm:p-8">
  <h1 class="text-lg font-semibold">{heading}</h1>
  {#if !config.loaded}
    <div class="mt-4 h-24 animate-pulse rounded-lg bg-slate-100 dark:bg-slate-800"></div>
  {:else if config.admin}
    <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">You're signed in as admin.</p>
    <a class="mt-4 inline-block text-sm font-medium" href={next}>Continue</a>
  {:else if !config.loginEnabled}
    <p class="mt-2 text-sm text-slate-600 dark:text-slate-400">
      Admin sign-in isn't set up on this server. Crawls, review and status are only available to the admin.
    </p>
    <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">To turn it on, set <code>CIVIC_ADMIN_PASSWORD_HASH</code> (see <code>civic hash-password</code>) and restart.</p>
  {:else}
    <p class="mt-1 text-sm text-slate-600 dark:text-slate-400">Crawls, review and status are for the site's admin. Everything else is public.</p>
    <form class="mt-5 space-y-4" onsubmit={submit}>
      <!-- A fixed user name lets password managers save and fill the password. -->
      <input type="text" name="username" value="admin" autocomplete="username" hidden readonly />
      <label class="block">
        <span class="label">Password</span>
        <!-- svelte-ignore a11y_autofocus -->
        <input class="input mt-1" type="password" name="password" autocomplete="current-password" required autofocus bind:value={password} disabled={busy} />
      </label>
      {#if error}
        <p class="text-sm text-rose-700 dark:text-rose-400" role="alert">{error}</p>
      {/if}
      <button class="btn-primary w-full" type="submit" disabled={busy || !password}>{busy ? 'Signing in…' : 'Sign in'}</button>
    </form>
  {/if}
</div>

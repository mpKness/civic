import { getJSON, postJSON } from './api.js';

// Server settings and the visitor's sign-in state, which the UI adapts to.
//   readOnly        controls are off for this visitor (signed out, or the server is read-only)
//   serverReadOnly  civic serve --read-only
//   admin           signed in as admin
//   loginEnabled    an admin password is set on the server
export const config = $state({ readOnly: true, serverReadOnly: false, admin: false, loginEnabled: false, loaded: false });

getJSON('/api/config')
  .then((c) => Object.assign(config, c, { loaded: true }))
  .catch(() => (config.loaded = true));

// signIn checks the password. On success the page reloads at next, so every
// view fetches again with the admin's extra data (suggestions, private
// controls).
export async function signIn(password, next = location.pathname + location.search) {
  await postJSON('/api/login', { password });
  location.assign(safeNext(next));
}

export async function signOut() {
  await postJSON('/api/logout');
  location.assign('/documents');
}

// Only same-site paths, so a crafted ?next= can't send the admin elsewhere.
function safeNext(next) {
  if (typeof next !== 'string' || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/\\') || next === '/login') {
    return '/documents';
  }
  return next;
}

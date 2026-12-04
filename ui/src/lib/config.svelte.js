import { getJSON } from './api.js';

// Server settings the UI adapts to.
export const config = $state({ readOnly: true, loaded: false });

getJSON('/api/config')
  .then((c) => Object.assign(config, c, { loaded: true }))
  .catch(() => (config.loaded = true));

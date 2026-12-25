import { council, shortPlace } from './council.svelte.js';
import { human } from './format.js';

// watchLabel says what an Issue's watched search looks for, e.g.
// “shelter” · Homelessness · Portland.
export function watchLabel(s) {
  const parts = [`“${s.q.trim()}”`];
  if (s.topic) parts.push(s.topicLabel || human(s.topic));
  if (s.type) parts.push(human(s.type));
  if (s.area) {
    const [layer, ...name] = s.area.split(':');
    parts.push((layer.endsWith('_district') ? 'District ' : '') + name.join(':'));
  }
  const c = council.list.length > 1 && council.list.find((c) => c.slug === s.council);
  if (c) parts.push(shortPlace(c.jurisdiction));
  return parts.join(' · ');
}

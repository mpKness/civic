// Plain-word outcomes. Every outcome comes from what the source recorded (a
// history action or the document's status); vote counts are shown next to
// it but never used to decide it.
import { formatDate, today } from './format.js';

export const outcomeClass = {
  passed: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300',
  failed: 'bg-rose-100 text-rose-800 dark:bg-rose-500/15 dark:text-rose-300',
  delayed: 'bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300',
  advanced: 'bg-sky-100 text-sky-800 dark:bg-sky-500/15 dark:text-sky-300',
  next: 'bg-sky-100 text-sky-800 dark:bg-sky-500/15 dark:text-sky-300',
  referred: 'bg-violet-100 text-violet-800 dark:bg-violet-500/15 dark:text-violet-300',
  withdrawn: 'bg-slate-200 text-slate-700 dark:bg-slate-700/60 dark:text-slate-300',
  heard: 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300',
  scheduled: 'bg-sky-50 text-sky-800 ring-1 ring-sky-200 ring-inset dark:bg-sky-500/10 dark:text-sky-300 dark:ring-sky-500/30',
};

// Dot and bar colors for outcome strips.
export const outcomeDot = {
  passed: 'bg-emerald-500',
  failed: 'bg-rose-500',
  delayed: 'bg-amber-500',
  advanced: 'bg-sky-600',
  referred: 'bg-violet-500',
  withdrawn: 'bg-slate-400',
  heard: 'bg-slate-300 dark:bg-slate-600',
  scheduled: 'bg-white ring-2 ring-sky-500 ring-inset dark:bg-slate-900',
};

export const outcomeWords = {
  passed: 'passed',
  failed: 'failed',
  delayed: 'continued',
  advanced: 'to second reading',
  referred: 'referred',
  withdrawn: 'withdrawn',
  heard: 'heard',
};

// score is "10–2" from a tally; absent and others are left to the caller.
export function score(t) {
  if (!t || (t.yes === 0 && t.no === 0)) return '';
  return `${t.yes}–${t.no}`;
}

// shortDate is "Dec 17" (no year) for dates in the current year.
export function shortDate(s) {
  if (!s) return '';
  const full = formatDate(s);
  return s.slice(0, 4) === today().slice(0, 4) ? full.replace(/, \d{4}$/, '') : full;
}

// docOutcome sums up where a document stands, for list rows:
// { key, label } where key picks the color.
export function docOutcome(d) {
  const t = d.tally;
  const sc = score(t);
  switch (d.status) {
    case 'passed':
      return { key: 'passed', label: sc ? `Passed ${sc}` : passedWord(d) };
    case 'failed':
      return { key: 'failed', label: sc ? `Failed ${sc}` : 'Failed' };
    case 'withdrawn':
      return { key: 'withdrawn', label: 'Withdrawn' };
    case 'placed_on_file':
      return { key: 'heard', label: 'Placed on file' };
    case 'referred':
      return { key: 'referred', label: d.next ? `Referred · ${shortDate(d.next)}` : 'Referred' };
  }
  if (d.next) return { key: 'next', label: `Up ${shortDate(d.next)}` };
  if (d.secondReading) return { key: 'advanced', label: 'Awaiting 2nd reading' };
  if (d.firstHeard) return { key: 'delayed', label: 'In progress' };
  return { key: 'heard', label: d.statusRaw || 'No action yet' };
}

function passedWord(d) {
  const r = (d.statusRaw ?? '').toLowerCase();
  if (r.includes('adopt')) return 'Adopted';
  if (r.includes('accept')) return 'Accepted';
  return 'Passed';
}

// stage is 0..4 for the progress track: introduced, first reading, second
// reading, decided. Items that are never voted on (reports, presentations)
// count as decided once placed on file or accepted.
export function stage(d) {
  if (['passed', 'failed', 'withdrawn', 'placed_on_file'].includes(d.status)) return 4;
  if (d.secondReading) return 3;
  if (d.firstHeard) return 2;
  return 1;
}

export const stageLabels = ['', 'Introduced', 'First hearing', 'Second reading', 'Decided'];

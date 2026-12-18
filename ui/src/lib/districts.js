// District colors, shared by avatars, district cards and badges. Six slots
// cover Metro's six districts; Portland uses the first four.
const bg = ['bg-sky-700', 'bg-violet-600', 'bg-orange-700', 'bg-emerald-700', 'bg-rose-700', 'bg-teal-700'];
const tint = [
  'bg-sky-50 text-sky-900 dark:bg-sky-500/10 dark:text-sky-200',
  'bg-violet-50 text-violet-900 dark:bg-violet-500/10 dark:text-violet-200',
  'bg-orange-50 text-orange-900 dark:bg-orange-500/10 dark:text-orange-200',
  'bg-emerald-50 text-emerald-900 dark:bg-emerald-500/10 dark:text-emerald-200',
  'bg-rose-50 text-rose-900 dark:bg-rose-500/10 dark:text-rose-200',
  'bg-teal-50 text-teal-900 dark:bg-teal-500/10 dark:text-teal-200',
];
const bar = ['bg-sky-600', 'bg-violet-500', 'bg-orange-600', 'bg-emerald-600', 'bg-rose-600', 'bg-teal-600'];
const border = ['border-sky-200 dark:border-sky-900', 'border-violet-200 dark:border-violet-900', 'border-orange-200 dark:border-orange-900', 'border-emerald-200 dark:border-emerald-900', 'border-rose-200 dark:border-rose-900', 'border-teal-200 dark:border-teal-900'];

function slot(d) {
  const n = parseInt(d, 10);
  return Number.isFinite(n) && n >= 1 ? (n - 1) % bg.length : -1;
}

export const districtBg = (d) => (slot(d) < 0 ? 'bg-slate-600' : bg[slot(d)]);
export const districtTint = (d) => (slot(d) < 0 ? 'bg-slate-50 text-slate-900 dark:bg-slate-800 dark:text-slate-100' : tint[slot(d)]);
export const districtBar = (d) => (slot(d) < 0 ? 'bg-slate-500' : bar[slot(d)]);
export const districtBorder = (d) => (slot(d) < 0 ? 'border-slate-200 dark:border-slate-800' : border[slot(d)]);

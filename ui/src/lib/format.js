const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

// formatDate turns YYYY-MM-DD into "Nov 12, 2026" without time zone shifts.
export function formatDate(s) {
  if (!s) return '';
  const [y, m, d] = s.split('-').map(Number);
  if (!y || !m || !d) return s;
  return `${months[m - 1]} ${d}, ${y}`;
}

// human turns "passed_to_second_reading" into "Passed to second reading".
export function human(s) {
  if (!s) return '';
  const t = s.replaceAll('_', ' ');
  return t[0].toUpperCase() + t.slice(1);
}

export function today() {
  const d = new Date();
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

// Wording for document links, from either end.

const forward = {
  cites: 'cites',
  amends: 'amends',
  replaces: 'replaces',
  repeals: 'repeals',
  related: 'is related to',
  companion: 'is a companion to',
};

const backward = {
  cites: 'is cited by',
  amends: 'is amended by',
  replaces: 'is replaced by',
  repeals: 'is repealed by',
  related: 'is related to',
  companion: 'is a companion to',
};

export const kindLabels = {
  cites: 'Cites',
  amends: 'Amends',
  replaces: 'Replaces',
  repeals: 'Repeals',
  related: 'Related to',
  companion: 'Companion to',
};

// linkFrom describes link l as seen from document number: the verb and the
// other end.
export function linkFrom(l, number) {
  if (l.from.number === number) return { verb: forward[l.kind] ?? l.kind, other: l.to };
  return { verb: backward[l.kind] ?? l.kind, other: l.from };
}

export function verb(kind) {
  return forward[kind] ?? kind;
}

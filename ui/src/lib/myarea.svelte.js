// The visitor's own areas (council district, neighborhood, ...) from "Find
// your district". Only the area names are kept, never the coordinates, and
// only in this browser (localStorage), so pages can offer "near you"
// without asking again. "Forget" clears it.
const KEY = 'civic.myArea';

export const myArea = $state({ result: load() });

function load() {
  try {
    // Older versions kept it in sessionStorage; carry it over once.
    const v = localStorage.getItem(KEY) ?? sessionStorage.getItem(KEY);
    return v ? JSON.parse(v) : null;
  } catch {
    return null;
  }
}

export function setMyArea(result) {
  myArea.result = result;
  try {
    if (result) localStorage.setItem(KEY, JSON.stringify(result));
    else localStorage.removeItem(KEY);
    sessionStorage.removeItem(KEY);
  } catch {
    // Storage may be off; the choice still lasts until the page closes.
  }
}

// myDistrict is the visitor's district in a boundary layer, e.g.
// council_district -> "2"; '' when unknown.
export function myDistrict(layer = 'council_district') {
  return myArea.result?.areas?.find((a) => a.layer === layer)?.name ?? '';
}

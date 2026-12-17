// Areas of the city a document is about, and the places a page names.

export const layerLabels = { council_district: 'Council district', neighborhood: 'Neighborhood', area: 'Area', citywide: 'Citywide' };

export const originLabels = {
  address: 'from an address on the page',
  district: 'district named on the page',
  neighborhood: 'neighborhood named on the page',
  area: 'area named on the page',
  citywide: 'page says citywide',
  manual: 'added by hand',
};

export const placeKindLabels = { address: 'Address', street: 'Street', taxlot: 'Tax lot', neighborhood: 'Neighborhood', area: 'Area', district: 'Council district', citywide: 'Citywide' };

export function areaHref(a) {
  return '/documents?area=' + encodeURIComponent(a.layer + ':' + a.name);
}

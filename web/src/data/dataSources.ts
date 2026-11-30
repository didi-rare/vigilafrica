// Data sources and their credits (feature-continental-coverage; decided
// 2026-11-29: attribute everything).
//
// The boundary credits mirror the licence and attribution of each entry in
// api/internal/boundaries/manifest.json; scripts/boundaries/survey.md lists
// them per country. Keep the two in step when a source changes.

// Short credit for the map's attribution control, next to the base-map
// credits MapLibre already shows from the tile sources.
export const BOUNDARY_ATTRIBUTION = 'Boundaries: OCHA/HDX COD-AB, geoBoundaries'

export type DataSource = {
  id: string
  title: string
  notice: string
  href: string
}

// The full notices, shown on the partner page's Data sources section. The
// base-map credits (OpenStreetMap, Esri World Imagery) stay on the map itself.
export const DATA_SOURCES: DataSource[] = [
  {
    id: 'eonet',
    title: 'Event data: NASA EONET',
    notice:
      'Natural events from NASA’s Earth Observatory Natural Event Tracker (EONET).',
    href: 'https://eonet.gsfc.nasa.gov/',
  },
  {
    id: 'gdacs',
    title: 'Flood areas: GDACS',
    notice:
      'Flood extents from the Global Disaster Alert and Coordination System (GDACS), a cooperation framework of the United Nations and the European Commission.',
    href: 'https://www.gdacs.org/',
  },
  {
    id: 'cod-ab',
    title: 'Administrative boundaries: OCHA COD-AB',
    notice:
      'States and countries from the Common Operational Datasets – Administrative Boundaries (COD-AB) of the UN Office for the Coordination of Humanitarian Affairs (OCHA), published on the Humanitarian Data Exchange (data.humdata.org) under CC BY-IGO 3.0, with the national source named in each country’s dataset. The boundaries and names shown and the designations used do not imply official endorsement or acceptance by the United Nations.',
    href: 'https://data.humdata.org/',
  },
  {
    id: 'geoboundaries',
    title: 'Country outlines: geoBoundaries',
    notice:
      'Outlines of Botswana, Burundi, Djibouti, Lesotho, Mauritius, Rwanda, Seychelles and Tanzania from geoBoundaries (Runfola, D. et al. (2020). geoBoundaries: A global database of political administrative boundaries. PLoS ONE 15(4): e0231866). Lesotho and Mauritius: © OpenStreetMap contributors, available under the Open Database License 1.0. Rwanda and Tanzania: source Sentinel-2 10-Meter Land Use/LandCover; Seychelles: source Simple Maps; all three under CC BY 4.0. Botswana, Burundi and Djibouti: public domain.',
    href: 'https://www.geoboundaries.org/',
  },
  {
    id: 'maxmind',
    title: 'Approximate location: MaxMind GeoLite',
    notice:
      'This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.',
    href: 'https://www.maxmind.com',
  },
]

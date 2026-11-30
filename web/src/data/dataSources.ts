// Data sources and their credits (feature-continental-coverage; decided
// 2026-11-29: attribute everything).
//
// The boundary credits mirror the licence and attribution of each entry in
// api/internal/boundaries/manifest.json; the per-country list
// (boundaryCredits.json) is derived from it, and scripts/boundaries/survey.md
// lists the same per country.

import { LICENCES } from './boundaryCredits'

// Short credit for the map's attribution control, next to the base-map
// credits MapLibre already shows from the tile sources. MapLibre renders it as
// HTML; the link leads to the full notices.
export const BOUNDARY_ATTRIBUTION_TEXT = 'Boundaries: OCHA/HDX COD-AB, geoBoundaries'
export const BOUNDARY_ATTRIBUTION =
  `<a href="/for-partners#data-sources">${BOUNDARY_ATTRIBUTION_TEXT}</a>`

export const GEOBOUNDARIES_URL = 'https://www.geoboundaries.org/'
export const OSM_COPYRIGHT_URL = 'https://www.openstreetmap.org/copyright'

// A notice is text with optional inline links.
export type NoticePart = string | { text: string; href: string }

export type DataSource = {
  id: string
  title: string
  notice: NoticePart[]
  // The source's own site; omitted when the card is VigilAfrica's own notice.
  href?: string
  // Licence texts and the material, listed after the notice.
  links?: { label: string; href: string }[]
}

const licenceLink = (id: 'cc-by-igo' | 'cc-by-4.0' | 'odbl-1.0') => ({
  label: `Licence: ${LICENCES[id].label}`,
  href: LICENCES[id].href as string,
})

// What VigilAfrica did to the boundary data (CC BY, CC BY-IGO and ODbL ask
// for changes to be indicated).
export const BOUNDARY_CHANGES_NOTICE =
  'Boundaries were converted, made valid, unioned into country outlines, renamed where the source contained spelling errors, and used to name events.'

// The full notices, shown on the partner page's Data sources section. The
// base-map credits (OpenStreetMap, Esri World Imagery) stay on the map itself.
export const DATA_SOURCES: DataSource[] = [
  {
    id: 'eonet',
    title: 'Event data: NASA EONET',
    notice: ['Natural events from NASA’s Earth Observatory Natural Event Tracker (EONET).'],
    href: 'https://eonet.gsfc.nasa.gov/',
  },
  {
    id: 'gdacs',
    title: 'Flood areas: GDACS',
    notice: [
      'Flood extents from the Global Disaster Alert and Coordination System (GDACS), a cooperation framework of the United Nations and the European Commission.',
    ],
    href: 'https://www.gdacs.org/',
  },
  {
    id: 'cod-ab',
    title: 'Administrative boundaries: OCHA COD-AB',
    notice: [
      'States and countries from the Common Operational Datasets – Administrative Boundaries (COD-AB) of the UN Office for the Coordination of Humanitarian Affairs (OCHA), published on the Humanitarian Data Exchange (data.humdata.org) under CC BY-IGO 3.0, with the national source named in each country’s dataset (listed below). The boundaries and names shown and the designations used do not imply official endorsement or acceptance by the United Nations.',
    ],
    href: 'https://data.humdata.org/',
    links: [
      licenceLink('cc-by-igo'),
      { label: 'COD-AB datasets on HDX', href: 'https://data.humdata.org/search?q=cod-ab' },
    ],
  },
  {
    id: 'geoboundaries',
    title: 'Country outlines: geoBoundaries',
    notice: [
      'Outlines of Botswana, Burundi, Djibouti, Lesotho, Mauritius, Rwanda, Seychelles and Tanzania from geoBoundaries (Runfola, D. et al. (2020). geoBoundaries: A global database of political administrative boundaries. PLoS ONE 15(4): e0231866). Lesotho and Mauritius: © OpenStreetMap contributors, available under the Open Database License 1.0. Rwanda and Tanzania: source Sentinel-2 10-Meter Land Use/LandCover; Seychelles: source Simple Maps; all three under CC BY 4.0. Botswana, Burundi and Djibouti: public domain.',
    ],
    href: GEOBOUNDARIES_URL,
    links: [licenceLink('odbl-1.0'), licenceLink('cc-by-4.0')],
  },
  {
    // ODbL 4.3: the notice a Produced Work made from an ODbL database carries.
    id: 'odbl-produced-work',
    title: 'Lesotho and Mauritius: ODbL notice',
    notice: [
      'Contains information from ',
      { text: 'geoBoundaries', href: GEOBOUNDARIES_URL },
      ', which is made available under the ',
      { text: 'ODbL', href: LICENCES['odbl-1.0'].href as string },
      '; ',
      { text: '© OpenStreetMap contributors', href: OSM_COPYRIGHT_URL },
      '.',
    ],
    href: LICENCES['odbl-1.0'].href as string,
  },
  {
    id: 'boundary-changes',
    title: 'Changes to the boundaries',
    notice: [BOUNDARY_CHANGES_NOTICE],
  },
  {
    id: 'maxmind',
    title: 'Approximate location: MaxMind GeoLite',
    notice: [
      'This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.',
    ],
    href: 'https://www.maxmind.com',
  },
]

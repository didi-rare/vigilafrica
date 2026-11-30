import { render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { axe } from 'vitest-axe'
import { MemoryRouter } from 'react-router'

import { ForPartners } from './ForPartners'

function renderPage() {
  return render(
    <MemoryRouter>
      <ForPartners />
    </MemoryRouter>,
  )
}

afterEach(() => {
  // The page sets document.title in an effect; reset between tests.
  document.title = ''
})

describe('ForPartners', () => {
  it('renders the page h1', () => {
    renderPage()
    expect(
      screen.getByRole('heading', { level: 1, name: /open event-data layer/i }),
    ).toBeInTheDocument()
  })

  it('routes partnership contact through GitHub (ADR-006: no published email)', () => {
    renderPage()
    // No mailto: link anywhere on the page.
    const mailto = document.querySelectorAll('a[href^="mailto:"]')
    expect(mailto).toHaveLength(0)
    // Primary CTA points at the GitHub issue tracker.
    const issueLinks = screen.getAllByRole('link', { name: /github issue|start a conversation/i })
    expect(issueLinks.length).toBeGreaterThan(0)
    expect(issueLinks[0]).toHaveAttribute('href', expect.stringContaining('github.com/didi-rare/vigilafrica/issues'))
  })

  it('states the supplementary / non-warranty framing', () => {
    renderPage()
    expect(screen.getByRole('heading', { name: /supplementary, never the sole source/i })).toBeInTheDocument()
  })

  it('links each licence, the ODbL notice and the material, and states the changes', () => {
    renderPage()
    const section = screen.getByRole('region', { name: /data sources/i })
    const hrefs = within(section).getAllByRole('link').map((l) => l.getAttribute('href'))
    for (const href of [
      'https://creativecommons.org/licenses/by/3.0/igo/',
      'https://creativecommons.org/licenses/by/4.0/',
      'https://opendatacommons.org/licenses/odbl/1-0/',
      'https://data.humdata.org/search?q=cod-ab',
    ]) {
      expect(hrefs).toContain(href)
    }

    // ODbL Produced Work notice, next to the boundary credits, with its links.
    const odbl = section.querySelector('[data-source-id="odbl-produced-work"]') as HTMLElement
    expect(odbl.textContent).toContain(
      'Contains information from geoBoundaries, which is made available under the ODbL; © OpenStreetMap contributors.',
    )
    const odblLinks = within(odbl).getAllByRole('link')
    expect(odblLinks.map((l) => [l.textContent, l.getAttribute('href')])).toEqual(
      expect.arrayContaining([
        ['geoBoundaries', 'https://www.geoboundaries.org/'],
        ['ODbL', 'https://opendatacommons.org/licenses/odbl/1-0/'],
        ['© OpenStreetMap contributors', 'https://www.openstreetmap.org/copyright'],
      ]),
    )
    const cards = [...section.querySelectorAll('[data-source-id]')].map((c) => c.getAttribute('data-source-id'))
    expect(cards.indexOf('odbl-produced-work')).toBe(cards.indexOf('geoboundaries') + 1)

    expect(section.textContent).toContain(
      'Boundaries were converted, made valid, unioned into country outlines, renamed where the source contained spelling errors, and used to name events.',
    )
  })

  it('credits every boundary country with its national source, licence and material', () => {
    renderPage()
    const list = screen.getByRole('list', { name: 'Boundary sources by country' })
    const items = within(list).getAllByRole('listitem')
    expect(items).toHaveLength(55)

    const ng = list.querySelector('[data-country-code="NG"]') as HTMLElement
    expect(ng.textContent).toContain('Office for the Surveyor General of the Federation of Nigeria (OSGOF)')
    expect(within(ng).getByRole('link', { name: 'CC BY-IGO 3.0' })).toHaveAttribute(
      'href', 'https://creativecommons.org/licenses/by/3.0/igo/')
    expect(within(ng).getByRole('link', { name: 'Dataset' })).toHaveAttribute(
      'href', 'https://data.humdata.org/dataset/cod-ab-nga')

    const ls = list.querySelector('[data-country-code="LS"]') as HTMLElement
    expect(ls.textContent).toContain('geoBoundaries, source OpenStreetMap, Wambacher')
    expect(within(ls).getByRole('link', { name: 'ODbL 1.0' })).toHaveAttribute(
      'href', 'https://opendatacommons.org/licenses/odbl/1-0/')
    expect(within(ls).getByRole('link', { name: 'File' }).getAttribute('href')).toMatch(
      /^https:\/\/www\.geoboundaries\.org\/data\/snapshots\/[0-9a-f]{64}\/gbOpen\/LSO\/ADM0\//)

    // Public domain has no licence text to link.
    const bw = list.querySelector('[data-country-code="BW"]') as HTMLElement
    expect(bw.textContent).toContain('Public domain')
    expect(within(bw).getAllByRole('link')).toHaveLength(1)
  })

  it('credits every data source with the notice it asks for', () => {
    renderPage()
    const section = screen.getByRole('region', { name: /data sources/i })
    expect(section).toHaveAttribute('id', 'data-sources')
    const text = section.textContent ?? ''
    for (const needle of [
      'NASA',
      'GDACS',
      'CC BY-IGO 3.0',
      'do not imply official endorsement or acceptance by the United Nations',
      'PLoS ONE 15(4): e0231866',
      'Lesotho and Mauritius: © OpenStreetMap contributors, available under the Open Database License 1.0',
      'CC BY 4.0',
      'This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.',
    ]) {
      expect(text).toContain(needle)
    }
    // Gabon and Madagascar are named states from HDX now, not geoBoundaries outlines.
    const outlines = section.querySelector('[data-source-id="geoboundaries"]') as HTMLElement
    expect(outlines.textContent).not.toMatch(/Gabon|Madagascar/)
  })

  it('sets a per-page document title', () => {
    renderPage()
    expect(document.title).toBe('For partners — VigilAfrica')
  })

  it('has no axe-detectable accessibility violations', async () => {
    const { container } = renderPage()
    const results = await axe(container)
    expect(results.violations).toHaveLength(0)
  })
})

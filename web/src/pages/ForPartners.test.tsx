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

  it('links the licence and the material, and states the changes', () => {
    renderPage()
    const section = screen.getByRole('region', { name: /data sources/i })
    const hrefs = within(section).getAllByRole('link').map((l) => l.getAttribute('href'))
    for (const href of [
      'https://creativecommons.org/licenses/by/3.0/igo/',
      'https://data.humdata.org/search?q=cod-ab',
    ]) {
      expect(hrefs).toContain(href)
    }
    // Every country is OCHA COD-AB since 2026-12-10: no geoBoundaries outline
    // card remains. Algeria's HDX file is OpenStreetMap data (P21), so the ODbL
    // Produced Work notice stays, scoped to Algeria's boundaries.
    const cards = [...section.querySelectorAll('[data-source-id]')].map((c) => c.getAttribute('data-source-id'))
    expect(cards).not.toContain('geoboundaries')
    const odbl = section.querySelector('[data-source-id="odbl-produced-work"]') as HTMLElement
    expect(odbl.textContent).toContain(
      'The boundaries of Algeria contain information from OpenStreetMap, which is made available under the ODbL; © OpenStreetMap contributors.',
    )
    expect(within(odbl).getAllByRole('link').map((l) => [l.textContent, l.getAttribute('href')])).toEqual(
      expect.arrayContaining([
        ['ODbL', 'https://opendatacommons.org/licenses/odbl/1-0/'],
        ['© OpenStreetMap contributors', 'https://www.openstreetmap.org/copyright'],
      ]),
    )

    expect(section.textContent).toContain(
      'Boundaries were converted, made valid, unioned into country outlines, renamed where the source contained spelling errors, and used to name events.',
    )

    // Decision P20: the disputed-area labelling rule is stated on the page.
    expect(cards).toContain('disputed-areas')
    const disputed = section.querySelector('[data-source-id="disputed-areas"]') as HTMLElement
    for (const text of ['Abyei', 'Hala’ib', 'Ilemi', 'comes first alphabetically', 'takes no position']) {
      expect(disputed.textContent).toContain(text)
    }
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

    // Lesotho was a geoBoundaries outline under ODbL until 2026-12-10.
    const ls = list.querySelector('[data-country-code="LS"]') as HTMLElement
    expect(ls.textContent).toContain('OCHA COD-AB')
    expect(within(ls).getByRole('link', { name: 'CC BY-IGO 3.0' })).toHaveAttribute(
      'href', 'https://creativecommons.org/licenses/by/3.0/igo/')
    expect(within(ls).getByRole('link', { name: 'Dataset' })).toHaveAttribute(
      'href', 'https://data.humdata.org/dataset/cod-ab-lso')
    // P21: Algeria's file is OpenStreetMap data labelled CC BY-IGO, so its
    // credit adds OpenStreetMap's and the ODbL; no other country's does.
    const dz = list.querySelector('[data-country-code="DZ"]') as HTMLElement
    expect(dz.textContent).toContain('source OpenStreetMap')
    expect(within(dz).getByRole('link', { name: '© OpenStreetMap contributors' })).toHaveAttribute(
      'href', 'https://www.openstreetmap.org/copyright')
    expect(within(dz).getByRole('link', { name: 'ODbL 1.0' })).toHaveAttribute(
      'href', 'https://opendatacommons.org/licenses/odbl/1-0/')
    expect(within(ng).queryByRole('link', { name: '© OpenStreetMap contributors' })).toBeNull()
    for (const item of items) {
      expect(item.textContent).toContain('OCHA COD-AB')
    }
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
      'This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com.',
    ]) {
      expect(text).toContain(needle)
    }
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

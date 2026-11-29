// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { SCENE3D_TEXT } from '../i18n/scene3dText'
import { ReplayLayerPending3d } from './ReplayLayerPending3d'

const t = SCENE3D_TEXT.en

describe('ReplayLayerPending3d', () => {
  it('says the layer is being built, with the server build progress', () => {
    render(<ReplayLayerPending3d layer={{ kind: 'building', fraction: 0.42 }} t={t} compact={false} />)
    const bar = screen.getByRole('progressbar')
    expect(bar.getAttribute('aria-valuenow')).toBe('42')
    expect(bar.getAttribute('aria-label')).toBe(t.layerBuilding)
    expect(screen.getByText(t.layerBuilding)).toBeTruthy()
    expect(screen.getByText('42%')).toBeTruthy()
  })

  it('names the download and the preparation once the build is over', () => {
    const { rerender } = render(<ReplayLayerPending3d layer={{ kind: 'downloading', fraction: 0.5 }} t={t} compact={false} />)
    expect(screen.getByText(t.layerDownloading)).toBeTruthy()
    rerender(<ReplayLayerPending3d layer={{ kind: 'preparing', fraction: 0.9 }} t={t} compact={false} />)
    expect(screen.getByText(t.layerPreparing)).toBeTruthy()
  })

  it('says the objects are shown in flat colors while their textures are on the way', () => {
    const { rerender } = render(<ReplayLayerPending3d layer={{ kind: 'building', fraction: 0.4, preview: true }} t={t} compact={false} />)
    expect(screen.getByText(t.layerPreviewBuilding)).toBeTruthy()
    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('40')
    rerender(<ReplayLayerPending3d layer={{ kind: 'downloading', fraction: 0.5, preview: true }} t={t} compact={false} />)
    expect(screen.getByText(t.layerPreviewDownloading)).toBeTruthy()
    rerender(<ReplayLayerPending3d layer={{ kind: 'preparing', fraction: 0.9, preview: true }} t={t} compact={false} />)
    expect(screen.getByText(t.layerPreviewPreparing)).toBeTruthy()
  })

  it('draws nothing without a layer to wait for', () => {
    const { container } = render(<ReplayLayerPending3d layer={null} t={t} compact={false} />)
    expect(container.firstChild).toBeNull()
  })

  it('leaves the percentage out in the compact corner view, as the loading screen does', () => {
    render(<ReplayLayerPending3d layer={{ kind: 'building', fraction: 0.42 }} t={t} compact />)
    expect(screen.queryByText('42%')).toBeNull()
  })

  it('never lets the bar leave 0 to 100', () => {
    render(<ReplayLayerPending3d layer={{ kind: 'building', fraction: 1.7 }} t={t} compact={false} />)
    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('100')
  })
})

// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/** Tests that the variant layer is prepared with the scene's KTX2 loader. */
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { LoadProgress3d } from '../model/loading3d_logic'
import type { ReplayScene3d } from '../scene3d/replayScene3d'
import { cachedLayerModel, sessionAssetCache } from '../scene3d/sessionAssetCache3d'
import { useVariantLayer } from './useVariantLayer'

const loadLayerModel = vi.hoisted(() => vi.fn(async (..._args: unknown[]) => ({ root: { traverse: vi.fn() }, dispose: vi.fn() })))
const fetchVariantBuffer = vi.hoisted(() => vi.fn(async (..._args: unknown[]): Promise<ArrayBuffer | null> => new ArrayBuffer(8)))
const fetchBVHCache = vi.hoisted(() => vi.fn(async (..._args: unknown[]): Promise<ArrayBuffer | null> => null))
const uploadBVHCache = vi.hoisted(() => vi.fn(async (..._args: unknown[]) => undefined))
vi.mock('../scene3d/mapModel', () => ({ loadLayerModel }))
vi.mock('../scene3d/variantLayer', () => ({ fetchVariantBuffer }))
vi.mock('@/lib/api/standalone', () => ({ fetchBVHCache, uploadBVHCache }))

describe('useVariantLayer', () => {
  vi.spyOn(console, 'info').mockImplementation(() => undefined)

  afterEach(() => {
    sessionAssetCache.clear()
  })

  it('hands the layer GLB to the scene\'s KTX2 loader', async () => {
    const textureLoader = { name: 'ktx2' }
    const scene = { mapLight: null, textureLoader, attachLayer: vi.fn(() => true), detachLayer: vi.fn() } as unknown as ReplayScene3d
    const progress = new LoadProgress3d()
    const { result } = renderHook(() => useVariantLayer(scene, '/api/variant.glb', false, progress))
    await waitFor(() => expect(result.current).toBe(true))
    expect(loadLayerModel).toHaveBeenCalledTimes(1)
    expect(loadLayerModel.mock.calls[0]).toContain(textureLoader)
  })

  it('reuses the session-cached layer on a second mount, without reloading its GLB', async () => {
    const textureLoader = { name: 'ktx2' }
    const scene = { mapLight: null, textureLoader, attachLayer: vi.fn(() => true), detachLayer: vi.fn() } as unknown as ReplayScene3d
    const firstProgress = new LoadProgress3d()
    const first = renderHook(() => useVariantLayer(scene, '/api/variant.glb', false, firstProgress))
    await waitFor(() => expect(first.result.current).toBe(true))
    first.unmount()

    loadLayerModel.mockClear()
    const secondProgress = new LoadProgress3d()
    const second = renderHook(() => useVariantLayer(scene, '/api/variant.glb', false, secondProgress))
    await waitFor(() => expect(second.result.current).toBe(true))
    expect(loadLayerModel).not.toHaveBeenCalled()
    expect(scene.attachLayer).toHaveBeenCalledTimes(2)
  })
})

describe('useVariantLayer while the server builds the layer', () => {
  const scene = { mapLight: null, textureLoader: {}, attachLayer: vi.fn(() => true), detachLayer: vi.fn() } as unknown as ReplayScene3d

  it('lets the load go on: it reports settled and defers the layer in the progress', async () => {
    const progress = new LoadProgress3d()
    const { result } = renderHook(() => useVariantLayer(scene, null, true, progress, true))
    await waitFor(() => expect(result.current).toBe(true))
    expect(progress.layerState()).toEqual({ kind: 'building', fraction: 0 })
  })

  it('still holds the load while the layer is only being checked', () => {
    const progress = new LoadProgress3d()
    const { result } = renderHook(() => useVariantLayer(scene, null, true, progress, false))
    expect(result.current).toBe(false)
    expect(progress.layerState()).toBeNull()
  })

  it('poses the layer once its build is over, without holding anything meanwhile', async () => {
    const progress = new LoadProgress3d()
    const attach = vi.fn(() => true)
    const posing = { mapLight: null, textureLoader: {}, attachLayer: attach, detachLayer: vi.fn() } as unknown as ReplayScene3d
    const { result, rerender } = renderHook(
      ({ path, pending, building }) => useVariantLayer(posing, path, pending, progress, building),
      { initialProps: { path: null as string | null, pending: true, building: true } },
    )
    expect(result.current).toBe(true)
    expect(attach).not.toHaveBeenCalled()
    rerender({ path: '/api/variant-built-late.glb', pending: false, building: false })
    await waitFor(() => expect(attach).toHaveBeenCalledTimes(1))
    expect(result.current).toBe(true)
    await waitFor(() => expect(progress.layerState()).toBeNull())
  })

  it('keeps today\'s wait for a layer that is ready from the start', async () => {
    const progress = new LoadProgress3d()
    const { result } = renderHook(() => useVariantLayer(scene, '/api/variant-ready.glb', false, progress, false))
    expect(result.current).toBe(false)
    await waitFor(() => expect(result.current).toBe(true))
  })
})

describe('useVariantLayer with a preview of the layer', () => {
  const PREVIEW = '/api/matches/abc/variant.glb?preview=1'
  const FULL = '/api/matches/abc/variant.glb'
  const sceneOf = () => ({ mapLight: null, textureLoader: {}, attachLayer: vi.fn((..._a: unknown[]) => true), detachLayer: vi.fn() })
  type Props = { path: string | null; pending: boolean; building: boolean; preview: string | null }
  const mount = (scene: ReturnType<typeof sceneOf>, progress: LoadProgress3d, initial: Props) =>
    renderHook(
      ({ path, pending, building, preview }: Props) => useVariantLayer(scene as unknown as ReplayScene3d, path, pending, progress, building, preview),
      { initialProps: initial },
    )
  const building: Props = { path: null, pending: true, building: true, preview: PREVIEW }
  const ready: Props = { path: FULL, pending: false, building: false, preview: null }

  afterEach(() => {
    sessionAssetCache.clear()
    loadLayerModel.mockClear()
    fetchVariantBuffer.mockClear()
    fetchBVHCache.mockClear()
    uploadBVHCache.mockClear()
  })

  it('poses the preview while the layer builds, then the full layer in its place, never leaving the map bare between them', async () => {
    const scene = sceneOf()
    const progress = new LoadProgress3d()
    const { result, rerender, unmount } = mount(scene, progress, building)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(1))
    const preview = scene.attachLayer.mock.calls[0]?.[0] as unknown as { dispose: ReturnType<typeof vi.fn> }
    // The load did not wait for it, and the bar says what is going on: preview posed, textures to come.
    expect(result.current).toBe(true)
    expect(progress.layerState()).toEqual({ kind: 'building', fraction: 0, preview: true })

    rerender(ready)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(2))
    const full = scene.attachLayer.mock.calls[1]?.[0]
    expect(full).not.toBe(preview)
    // `attachLayer` replaces the posed layer itself: nothing detached the preview before the full one came.
    expect(scene.detachLayer).not.toHaveBeenCalled()
    await waitFor(() => expect(progress.layerState()).toBeNull())
    // The preview's model is released once replaced; the full one is the session's, kept.
    expect(preview.dispose).toHaveBeenCalledTimes(1)
    unmount()
    expect(scene.detachLayer).toHaveBeenCalledTimes(1)
  })

  it('loads the preview on its own: no progress, no cached model, no ray-index sidecar read or written', async () => {
    const scene = sceneOf()
    const progress = new LoadProgress3d()
    mount(scene, progress, building)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(1))
    expect(fetchVariantBuffer.mock.calls.map((c) => c[0])).toEqual([PREVIEW])
    // Not the layer's own download: the bar must not read "downloading" for a preview.
    expect(progress.layerState()?.kind).toBe('building')
    expect(fetchBVHCache).not.toHaveBeenCalled()
    expect(uploadBVHCache).not.toHaveBeenCalled()
    expect(cachedLayerModel(PREVIEW)).toBeUndefined()
  })

  it('does not pose a preview that arrives after the full layer', async () => {
    const scene = sceneOf()
    const progress = new LoadProgress3d()
    let release: (b: ArrayBuffer) => void = () => undefined
    fetchVariantBuffer.mockImplementationOnce(() => new Promise<ArrayBuffer>((resolve) => { release = resolve }))
    const { rerender } = mount(scene, progress, building)
    rerender(ready)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(1))
    const full = scene.attachLayer.mock.calls[0]?.[0]
    release(new ArrayBuffer(8))
    await act(async () => { await new Promise((r) => setTimeout(r, 20)) })
    expect(scene.attachLayer).toHaveBeenCalledTimes(1)
    expect(scene.attachLayer.mock.calls[0]?.[0]).toBe(full)
  })

  it('keeps the preview when the full layer cannot be loaded, and still settles', async () => {
    const scene = sceneOf()
    const progress = new LoadProgress3d()
    vi.spyOn(console, 'warn').mockImplementation(() => undefined)
    const { result, rerender } = mount(scene, progress, building)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(1))
    loadLayerModel.mockRejectedValueOnce(new Error('unreadable'))
    rerender(ready)
    await waitFor(() => expect(progress.layerState()).toBeNull())
    expect(result.current).toBe(true)
    expect(scene.attachLayer).toHaveBeenCalledTimes(1)
    expect(scene.detachLayer).not.toHaveBeenCalled()
  })

  it('takes the preview off the scene when the match is left', async () => {
    const scene = sceneOf()
    const { unmount } = mount(scene, new LoadProgress3d(), building)
    await waitFor(() => expect(scene.attachLayer).toHaveBeenCalledTimes(1))
    const preview = scene.attachLayer.mock.calls[0]?.[0] as unknown as { dispose: ReturnType<typeof vi.fn> }
    unmount()
    expect(scene.detachLayer).toHaveBeenCalledTimes(1)
    expect(preview.dispose).toHaveBeenCalledTimes(1)
  })

  it('does not load a preview before the map is posed', async () => {
    const progress = new LoadProgress3d()
    const { result } = renderHook(() => useVariantLayer(null, null, true, progress, true, PREVIEW))
    expect(result.current).toBe(true)
    await act(async () => { await new Promise((r) => setTimeout(r, 10)) })
    expect(fetchVariantBuffer).not.toHaveBeenCalled()
  })

  it('changes nothing for a layer that is ready from the start', async () => {
    const scene = sceneOf()
    const progress = new LoadProgress3d()
    const { result } = mount(scene, progress, ready)
    expect(result.current).toBe(false)
    await waitFor(() => expect(result.current).toBe(true))
    expect(scene.attachLayer).toHaveBeenCalledTimes(1)
    expect(fetchVariantBuffer.mock.calls.every((c) => c[0] === FULL)).toBe(true)
    expect(progress.layerState()).toBeNull()
  })
})

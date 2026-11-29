// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * useVariantLayer — places the match variant's object layer on the loaded 3D map.
 *
 * The layer's GLB download starts as soon as its path is known, alongside the map's (its size
 * weighs in the loading bar from the start); its preparation waits for the posed map (`scene`),
 * whose baked light it reuses. Every step reports into `progress`. Absent (no variant, 404, or a
 * failed build), nothing; on failure, a warning and the map stays alone. Either way the hook
 * returns true once the layer is settled, so the load does not finish before it.
 *
 * One case does not wait: a layer the server is still building (`building`). The map is open
 * without it (the hook returns true at once, `progress.deferLayer`), and the layer is downloaded,
 * prepared and posed on the open scene when its build is over; `progress.layerState` is what the
 * view shows meanwhile. A layer that is ready, or being checked, holds the load as always. The layer is
 * removed when the scene or the path changes, and with the scene; a layer arriving after that is
 * never attached. The layer itself is session-cached by its served path (`sessionAssetCache3d`): a
 * reopened match with the same variant finds it already decoded, and nothing here disposes it
 * directly — the cache does, only when evicted.
 *
 * While that build runs the server may have written its PREVIEW (`previewPath`): the same geometry
 * in flat colors, no textures, ready long before the full layer. It is loaded and posed like the
 * layer, on its own: it reports no byte or step into `progress` (those are the full layer's), is
 * neither session-cached nor given a ray-index sidecar (the sidecar belongs to the full file), and
 * only tells `progress.previewPosed`. When the full layer is ready, `attachLayer` replaces the
 * preview on the scene without the map going bare in between (the preview's effect is not undone
 * when the path arrives), and the preview's model is disposed once replaced. Its geometry is the
 * full layer's, so the collision and the floor under the players do not move at the replacement.
 */
import { useEffect, useRef, useState } from 'react'

import { fetchBVHCache, uploadBVHCache } from '@/lib/api/standalone'

import type { LoadProgress3d } from '../model/loading3d_logic'
import { noteStall } from '../model/playbackStall'
import type { ReplayScene3d } from '../scene3d/replayScene3d'
import { loadLayerModel, type SurfaceModel } from '../scene3d/mapModel'
import { mark, runWhenIdle, timedSync } from '../scene3d/perf3d'
import { cachedLayerModel, layerModelKey, sessionAssetCache, storeLayerModel } from '../scene3d/sessionAssetCache3d'
import { fetchVariantBuffer } from '../scene3d/variantLayer'

type Prefetch = {
  path: string
  progress: LoadProgress3d
  buffer: Promise<ArrayBuffer | null>
  /** The layer's ray-index sidecar, fetched alongside the buffer so a cache hit costs no extra
   *  round trip; null (never rejects) when absent, stale, or the fetch failed. */
  bvhCache: Promise<ArrayBuffer | null>
}

/**
 * `variantPath`: the layer's URL once the server has it; `pending`: true while the server still
 * resolves or builds it (the load waits, unless `building`: the server is building it and the load
 * goes on without it); `previewPath`: the layer's preview while it is being built (see above).
 * Returns true once the layer no longer holds the load for `progress`: settled, or deferred.
 */
export function useVariantLayer(
  scene: ReplayScene3d | null,
  variantPath: string | null,
  pending: boolean,
  progress: LoadProgress3d,
  building = false,
  previewPath: string | null = null,
): boolean {
  const [settledFor, setSettledFor] = useState<LoadProgress3d | null>(null)
  // Deferred for the life of the progress, like `deferLayer`: the layer's own states after that do not hold the load again.
  const [deferredFor, setDeferredFor] = useState<LoadProgress3d | null>(null)
  const prefetch = useRef<Prefetch | null>(null)
  // What the effect's cleanup reads about the NEXT run (it runs after the render that changes them).
  const latest = useRef({ scene, variantPath })
  latest.current = { scene, variantPath }
  // The posed preview's model: not session-cached, so its owner disposes it once it is replaced or removed.
  const preview = useRef<SurfaceModel | null>(null)

  // The download, before the map is posed. Skipped when the layer is already session-cached: a
  // reopened match on the same variant has nothing to prefetch.
  useEffect(() => {
    if (!variantPath || cachedLayerModel(variantPath)) return
    const abort = new AbortController()
    const buffer = fetchVariantBuffer(variantPath, abort.signal, (loaded, total) => progress.variantBytes(loaded, total))
    buffer.catch(() => {})
    const bvhCache = fetchBVHCache(variantPath, abort.signal)
    const entry = { path: variantPath, progress, buffer, bvhCache }
    prefetch.current = entry
    return () => {
      abort.abort()
      if (prefetch.current === entry) prefetch.current = null
    }
  }, [variantPath, progress])

  // The preparation and the pose, once the map is posed: the preview while the layer builds, the layer itself once it is ready.
  useEffect(() => {
    if (!variantPath) {
      if (pending) {
        progress.variantBuilding()
        if (building) {
          progress.deferLayer()
          setDeferredFor(progress)
        }
      } else {
        progress.variantNone()
        setSettledFor(progress)
      }
      if (!pending || !previewPath) return
    }
    if (!scene) return
    const isPreview = !variantPath
    const layerPath = variantPath ?? previewPath
    if (!layerPath) return
    const abort = new AbortController()
    let alive = true
    const key = layerModelKey(layerPath)
    if (isPreview) {
      void posePreview(scene, layerPath, abort.signal, () => alive, preview, () => progress.previewPosed())
      return () => {
        alive = false
        abort.abort()
        // The full layer's path arrived: it replaces the preview on the scene when it is posed, so
        // the preview stays until then. Anything else (the scene or the quality changed, the match is
        // left, the build failed) takes it off.
        const next = latest.current
        if (next.scene === scene && next.variantPath !== null) return
        scene.detachLayer()
        disposeHeld(preview)
      }
    }
    void (async () => {
      try {
        let layer = cachedLayerModel(layerPath)
        // Packs the freshly built ray index to store server-side, once the layer is posed; stays
        // null on a cache hit and when a used sidecar already matched (see the map's own `attach` effect).
        let packBvhUpload: (() => ArrayBuffer) | null = null
        if (layer) {
          // Warm load: see the map's own cache hit above — nothing to fetch, decode or index.
          mark('cache-hit:layer')
          progress.variantBytes(1, 1)
          progress.step('variant-decode', 1, 1)
          progress.step('variant-index', 1, 1)
        } else {
          const entry = prefetch.current
          const samePrefetch = entry && entry.path === layerPath && entry.progress === progress
          const pre = samePrefetch ? entry.buffer : fetchVariantBuffer(layerPath, abort.signal, (loaded, total) => progress.variantBytes(loaded, total))
          const bvhPre = samePrefetch ? entry.bvhCache : fetchBVHCache(layerPath, abort.signal)
          const [buffer, bvhCache] = await Promise.all([pre, bvhPre])
          // The buffer is read once: the layer holds what it needs, the 100+ MB file is released.
          if (prefetch.current?.buffer === pre) prefetch.current = null
          if (!alive) return
          if (!buffer) progress.variantNone()
          else {
            layer = await loadLayerModel(buffer, scene.mapLight, (step, done = 0, total = 0) =>
              progress.step(step === 'materials' ? 'variant-decode' : 'variant-index', done, total), scene.textureLoader, bvhCache)
            storeLayerModel(layerPath, layer)
            packBvhUpload = layer.bvhUpload
          }
        }
        if (layer) {
          const resolvedLayer = layer
          // Not attached (unmounted meanwhile, or no map posed yet): the cache still holds the
          // layer unpinned, for a later try, instead of it being disposed here.
          // The pose is one long task: on a scene already playing, the film must not run over it.
          const poseStart = performance.now()
          const posed = alive && timedSync('variant:attach', () => scene.attachLayer(resolvedLayer))
          noteStall(poseStart, performance.now())
          if (!posed) {
            // no-op
          } else {
            // Replaced on the scene by `attachLayer`: the preview's model has no more use.
            disposeHeld(preview)
            sessionAssetCache.acquire(key)
            // Off the critical path, after an idle moment, same as the map's own upload: the pack
            // (`serializeBVHCache`) and the upload both run after the layer is posed, never
            // before. Never runs on a cache hit or when a used sidecar matched.
            if (packBvhUpload) {
              const pack = packBvhUpload
              runWhenIdle(() => {
                if (abort.signal.aborted) return
                void uploadBVHCache(layerPath, pack(), abort.signal)
              })
            }
          }
        }
      } catch (err) {
        if (!alive) return
        console.warn('3D replay: variant object layer not loaded, map stays alone', layerPath, err)
      }
      if (!alive) return
      progress.variantSettled()
      setSettledFor(progress)
    })()
    return () => {
      alive = false
      abort.abort()
      scene.detachLayer()
      disposeHeld(preview)
      sessionAssetCache.release(key)
    }
  }, [scene, variantPath, pending, progress, building, previewPath])

  return settledFor === progress || deferredFor === progress
}

/** disposeHeld disposes the model held in `held` and empties it. */
function disposeHeld(held: { current: SurfaceModel | null }): void {
  const model = held.current
  held.current = null
  model?.dispose()
}

/**
 * posePreview loads the layer's preview and poses it on `scene`, unless the effect that asked for it
 * is over (`alive`) by the time it is ready. Best effort: the full layer is what the match waits
 * for, so a preview that cannot be loaded is only logged. The posed model goes to `held`; one that
 * is not posed is disposed here.
 */
async function posePreview(
  scene: ReplayScene3d,
  path: string,
  signal: AbortSignal,
  alive: () => boolean,
  held: { current: SurfaceModel | null },
  posed: () => void,
): Promise<void> {
  try {
    const buffer = await fetchVariantBuffer(path, signal)
    if (!buffer || !alive()) return
    const layer = await loadLayerModel(buffer, scene.mapLight, undefined, scene.textureLoader, null)
    if (!alive() || !scene.attachLayer(layer)) {
      layer.dispose()
      return
    }
    disposeHeld(held)
    held.current = layer
    posed()
  } catch (err) {
    if (alive()) console.warn('3D replay: variant layer preview not loaded', path, err)
  }
}

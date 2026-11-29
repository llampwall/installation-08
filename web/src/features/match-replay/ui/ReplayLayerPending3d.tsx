// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
import type { Scene3dText } from '../i18n/scene3dText'
import type { LayerState } from '../model/loading3d_logic'

function layerMessage(layer: LayerState, t: Scene3dText): string {
  switch (layer.kind) {
    case 'building': return layer.preview ? t.layerPreviewBuilding : t.layerBuilding
    case 'downloading': return layer.preview ? t.layerPreviewDownloading : t.layerDownloading
    case 'preparing': return layer.preview ? t.layerPreviewPreparing : t.layerPreparing
  }
}

/**
 * The variant layer's progress once the match is open without it: what it is doing and how far
 * along, in the loading overlay's own style, at the bottom center so it covers neither the score
 * nor the corner minimap. Nothing without a layer to wait for.
 */
export function ReplayLayerPending3d({ layer, t, compact }: {
  layer: LayerState | null
  t: Scene3dText
  compact: boolean
}) {
  if (!layer) return null
  const message = layerMessage(layer, t)
  const percent = Math.round(Math.max(0, Math.min(1, layer.fraction)) * 100)
  return (
    <div className="pointer-events-none absolute inset-x-0 bottom-3 flex justify-center">
      <div className="flex flex-col items-center gap-1 rounded-md border border-border bg-card/90 px-3 py-1.5 text-xs text-muted-foreground">
        <div>{message}</div>
        <div role="progressbar" aria-label={message} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}
          className="h-1.5 overflow-hidden rounded-full bg-muted" style={{ width: compact ? 120 : 200 }}>
          <div className="h-full rounded-full bg-primary transition-[width] duration-150" style={{ width: `${percent}%` }} />
        </div>
        {!compact && <div>{percent}%</div>}
      </div>
    </div>
  )
}

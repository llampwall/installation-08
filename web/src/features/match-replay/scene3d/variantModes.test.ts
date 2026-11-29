// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * variantModes.test.ts — a map's layer holds the objects of every game mode; the ones the match's
 * mode does not create are gone before the layer is built (`loadLayerModel`'s `modes`): they are
 * not drawn, not in the ray index, not a ground the players stand on or a wall the camera meets,
 * and not in the inspector's object table.
 */
import * as THREE from 'three'
import { describe, expect, it } from 'vitest'

import { Ground } from './actionKit'
import { loadLayerModel } from './mapModel'
import type { ModeLabels } from './modeMarks'

/** A horizontal 2 u square at height 1, one geometry for every placement below. */
const SQUARE = [-1, 1, -1, 1, 1, -1, 1, 1, 1, -1, 1, 1]
const INDICES = [0, 2, 1, 0, 3, 2]

const at = (x: number, y: number, z: number) => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1]

const FLAG_LABEL = 10
const KIT_LABEL = 20
const COVER_LABEL = 30

/**
 * layerGlb: a layer in the writer's shape. Placements of one shared mesh: a crate at x 0 (in
 * every mode), a flag stand at x 10 (`include` FLAG_LABEL), a cover at x 20 (removed by the mode
 * that excludes COVER_LABEL) and a kit root at z 30 (`include` KIT_LABEL) whose child piece is a
 * node of its own. The object table has one row per object.
 */
function layerGlb(): ArrayBuffer {
  const bin = new ArrayBuffer(60)
  new Float32Array(bin, 0, 12).set(SQUARE)
  new Uint16Array(bin, 48, 6).set(INDICES)
  const json = {
    asset: { version: '2.0' },
    scene: 0,
    scenes: [{
      nodes: [0, 1, 2, 3],
      extras: {
        levelupObjects: [
          { index: 0, type: 1, min: [-1, -1, 1], max: [1, 1, 1] },
          { index: 1, type: 2, min: [9, -1, 1], max: [11, 1, 1], modes: { include: [FLAG_LABEL] } },
          { index: 2, type: 3, min: [19, -1, 1], max: [21, 1, 1], modes: { exclude: [COVER_LABEL] } },
          { index: 3, type: 4, min: [-1, -31, 1], max: [1, -29, 1], modes: { include: [KIT_LABEL] } },
        ],
      },
    }],
    nodes: [
      { name: 'structure', mesh: 0, matrix: at(0, 0, 0) },
      { name: 'structure', mesh: 0, matrix: at(10, 0, 0), extras: { levelupModes: { include: [FLAG_LABEL] } } },
      { name: 'structure', mesh: 0, matrix: at(20, 0, 0), extras: { levelupModes: { exclude: [COVER_LABEL] } } },
      { matrix: at(0, 0, 30), children: [4], extras: { levelupModes: { include: [KIT_LABEL] } } },
      { name: 'structure', mesh: 0, matrix: at(0, 0, 0) },
    ],
    meshes: [{ primitives: [{ attributes: { POSITION: 0 }, indices: 1, material: 0 }] }],
    materials: [{ name: 'mat_caisse', extras: { shader: 0x377bfad9 } }],
    accessors: [
      { bufferView: 0, componentType: 5126, count: 4, type: 'VEC3', min: [-1, 1, -1], max: [1, 1, 1] },
      { bufferView: 1, componentType: 5123, count: 6, type: 'SCALAR' },
    ],
    bufferViews: [
      { buffer: 0, byteOffset: 0, byteLength: 48, target: 34962 },
      { buffer: 0, byteOffset: 48, byteLength: 12, target: 34963 },
    ],
    buffers: [{ byteLength: 60 }],
  }
  const text = new TextEncoder().encode(JSON.stringify(json))
  const jsonLength = Math.ceil(text.length / 4) * 4
  const out = new Uint8Array(12 + 8 + jsonLength + 8 + bin.byteLength)
  const view = new DataView(out.buffer)
  view.setUint32(0, 0x46546c67, true)
  view.setUint32(4, 2, true)
  view.setUint32(8, out.length, true)
  view.setUint32(12, jsonLength, true)
  view.setUint32(16, 0x4e4f534a, true)
  out.fill(0x20, 20, 20 + jsonLength)
  out.set(text, 20)
  const binAt = 20 + jsonLength
  view.setUint32(binAt, bin.byteLength, true)
  view.setUint32(binAt + 4, 0x004e4942, true)
  out.set(new Uint8Array(bin), binAt + 8)
  return out.buffer
}

/** The x, z of each ground surface's placement. */
const placements = (meshes: readonly THREE.Mesh[]) => meshes.map((m) => {
  m.updateWorldMatrix(true, false)
  const p = new THREE.Vector3().setFromMatrixPosition(m.matrixWorld)
  return [p.x, p.z]
}).sort((a, b) => a[0] - b[0] || a[1] - b[1])

const NO_LABELS: ModeLabels = { include: [], exclude: [] }

describe('loadLayerModel with the match mode', () => {
  it('a mode that creates every object keeps them all', async () => {
    const layer = await loadLayerModel(layerGlb(), null, undefined, null, null, { include: [FLAG_LABEL, KIT_LABEL], exclude: [] })
    expect(placements(layer.pickables)).toEqual([[0, 0], [0, 30], [10, 0], [20, 0]])
    expect(layer.surfaces).toHaveLength(4)
    layer.dispose()
  })

  it('a mode without the flag and the kit loses exactly them, and keeps what has no mark', async () => {
    const layer = await loadLayerModel(layerGlb(), null, undefined, null, null, NO_LABELS)
    expect(placements(layer.pickables)).toEqual([[0, 0], [20, 0]])
    expect(layer.surfaces).toHaveLength(2)
    expect(layer.seeThrough).toHaveLength(0)
    layer.dispose()
  })

  it('a mode that excludes the cover loses the cover', async () => {
    const layer = await loadLayerModel(layerGlb(), null, undefined, null, null, { include: [FLAG_LABEL, KIT_LABEL], exclude: [COVER_LABEL] })
    expect(placements(layer.pickables)).toEqual([[0, 0], [0, 30], [10, 0]])
    layer.dispose()
  })

  it('an unknown mode (no labels sent) is the mode that activates none', async () => {
    const layer = await loadLayerModel(layerGlb(), null)
    expect(placements(layer.pickables)).toEqual([[0, 0], [20, 0]])
    layer.dispose()
  })

  it('a hidden object is no ground: the players do not stand on it, and the camera does not meet it', async () => {
    const hidden = await loadLayerModel(layerGlb(), null, undefined, null, null, NO_LABELS)
    const shown = await loadLayerModel(layerGlb(), null, undefined, null, null, { include: [FLAG_LABEL, KIT_LABEL], exclude: [] })
    const withFlag = new Ground([...shown.pickables], 10)
    const withoutFlag = new Ground([...hidden.pickables], 10)
    expect(withFlag.floorY(10, 0, null)).toBeCloseTo(1)
    expect(withoutFlag.floorY(10, 0, null)).not.toBeCloseTo(1)
    expect(withoutFlag.floorY(0, 0, null)).toBeCloseTo(1)
    // A ray off the squares' shared diagonal, as the camera's sight casts it: the shown flag stand
    // blocks it, the hidden one does not, the crate (in every mode) does.
    const ray = (surfaces: readonly THREE.Mesh[], x: number) => {
      for (const s of surfaces) s.updateWorldMatrix(true, false)
      return new THREE.Raycaster(new THREE.Vector3(x + 0.3, 5, 0), new THREE.Vector3(0, -1, 0)).intersectObjects([...surfaces], false).length
    }
    expect(ray(shown.pickables, 10)).toBe(1)
    expect(ray(hidden.pickables, 10)).toBe(0)
    expect(ray(hidden.pickables, 0)).toBe(1)
    hidden.dispose()
    shown.dispose()
  })

  it('the inspector table lists the objects of the mode only', async () => {
    const layer = await loadLayerModel(layerGlb(), null, undefined, null, null, NO_LABELS)
    const table = layer.root.userData.levelupObjects as { index: number }[]
    expect(table.map((o) => o.index)).toEqual([0, 2])
    layer.dispose()
  })

  it('the ray index is built for the geometries the mode keeps', async () => {
    const layer = await loadLayerModel(layerGlb(), null, undefined, null, null, NO_LABELS)
    for (const m of layer.pickables) expect(m.geometry.boundsTree).toBeDefined()
    layer.dispose()
  })
})

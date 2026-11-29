// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * modeMarks.ts — THE OBJECTS THE MATCH'S MODE DOES NOT CREATE.
 *
 * A map's variant layer holds the objects of every game mode. Those whose presence depends on the
 * mode carry marks (`levelupModes` in their node's extras, `modes` in their row of the object
 * table `levelupObjects`): the `<mode>_include` filters they carry and the `<mode>_exclude`
 * labels that remove them. The server says which labels the match's mode activates (`modeLabels`
 * of the variant's state, `mapmesh.ModeLabels`); at load, an object the mode does not create is
 * removed from the layer before anything is built from it (families, ray index, collisions,
 * shadows, the inspector's table), so what is drawn, collided with and listed is the layer a
 * build for that one mode used to hold.
 *
 * The rule is the Go one (`himap.FiltresMode.Ecarte`, which the writer applied before the layer
 * held every mode): `internal/mapmesh/testdata/mode_marks_cases.json` holds the cases both sides
 * answer, tested in `modeMarks.test.ts` here and `TestModeCasesFile` there.
 */
import type * as THREE from 'three'

/** An object's mode marks, as the GLB publishes them: hashes of mode labels. */
export interface ModeMarks {
  include?: number[]
  exclude?: number[]
}

/** The mode labels the match's game mode activates, as the variant's state sends them. */
export interface ModeLabels {
  include: number[]
  exclude: number[]
}

/** The extras key of a node's marks (`himap.CleModesGLB`) and of the layer's object table. */
const NODE_KEY = 'levelupModes'
const TABLE_KEY = 'levelupObjects'

/**
 * hiddenByMode: the mode does not create the object. One of its labels is an exclusion of the
 * mode, or it carries inclusion filters and none is the mode's. `active` null is a match of
 * unknown mode, which activates no label.
 */
export function hiddenByMode(marks: ModeMarks | null | undefined, active: ModeLabels | null): boolean {
  if (!marks) return false
  if (marks.exclude?.some((h) => active?.exclude.includes(h))) return true
  if (!marks.include || marks.include.length === 0) return false
  return !marks.include.some((h) => active?.include.includes(h))
}

/** parseModeLabels reads the `modeLabels` of a variant state body; undefined when it is not one. */
export function parseModeLabels(value: unknown): ModeLabels | undefined {
  if (typeof value !== 'object' || value === null) return undefined
  const { include, exclude } = value as Record<string, unknown>
  const hashes = (v: unknown): v is number[] => Array.isArray(v) && v.every((h) => typeof h === 'number')
  return hashes(include) && hashes(exclude) ? { include, exclude } : undefined
}

type TableRow = { modes?: ModeMarks }

/**
 * hideOtherModes removes from a layer's `root` the objects `active` does not create, with their
 * rows of the object table (`levelupObjects`, replaced by the rows kept). Returns the number of
 * objects removed. Run it right after the GLB is parsed, before the layer is read for anything.
 */
export function hideOtherModes(root: THREE.Object3D, active: ModeLabels | null): number {
  const hidden: THREE.Object3D[] = []
  root.traverse((o) => {
    if (hiddenByMode(o.userData?.[NODE_KEY] as ModeMarks | undefined, active)) hidden.push(o)
  })
  for (const o of hidden) o.removeFromParent()
  const table = root.userData?.[TABLE_KEY]
  if (Array.isArray(table) && table.some((row: TableRow) => row.modes)) {
    root.userData[TABLE_KEY] = table.filter((row: TableRow) => !hiddenByMode(row.modes, active))
  }
  return hidden.length
}

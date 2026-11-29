// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.
/**
 * modeMarks.test.ts — the viewer's rule for hiding the objects the match's mode does not create.
 *
 * The rule exists twice: Go (`himap.FiltresMode.Ecarte`, which the writer applied before the layer
 * held every mode) and here. `internal/mapmesh/testdata/mode_marks_cases.json` holds the cases,
 * each with the verdict of the old writer (the Go test `TestModeCasesFile` keeps the file true);
 * this test holds the viewer to the same verdicts.
 */
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import * as THREE from 'three'
import { describe, expect, it } from 'vitest'

import { hiddenByMode, hideOtherModes, parseModeLabels, type ModeLabels, type ModeMarks } from './modeMarks'

interface ModeCase {
  name: string
  mode: string
  labels: string[]
  marks: { include: number[]; exclude: number[] }
  active: ModeLabels
  hidden: boolean
}

const REPO_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../../..')
const casesPath = path.join(REPO_DIR, 'internal/mapmesh/testdata/mode_marks_cases.json')
const cases = JSON.parse(readFileSync(casesPath, 'utf8')) as ModeCase[]

describe('hiddenByMode', () => {
  it("gives the old writer's verdict on every case of the shared file", () => {
    expect(cases.length).toBeGreaterThan(50)
    for (const c of cases) {
      expect(hiddenByMode(c.marks, c.active), `${c.name} in "${c.mode}"`).toBe(c.hidden)
    }
    expect(cases.some((c) => c.hidden)).toBe(true)
    expect(cases.some((c) => !c.hidden && (c.marks.include.length > 0 || c.marks.exclude.length > 0))).toBe(true)
  })

  it('an object without marks exists in every mode; an unknown mode keeps what has no inclusion filter', () => {
    expect(hiddenByMode(undefined, { include: [], exclude: [] })).toBe(false)
    expect(hiddenByMode({ include: [1] }, null)).toBe(true)
    expect(hiddenByMode({ exclude: [2] }, null)).toBe(false)
  })

  it('an exclusion of the mode hides the object whatever else it carries', () => {
    expect(hiddenByMode({ include: [1], exclude: [2] }, { include: [1], exclude: [2] })).toBe(true)
    expect(hiddenByMode({ include: [1], exclude: [2] }, { include: [1], exclude: [] })).toBe(false)
  })
})

describe('parseModeLabels', () => {
  it('reads the labels of a state body, and nothing from anything else', () => {
    expect(parseModeLabels({ include: [3, -4], exclude: [5] })).toEqual({ include: [3, -4], exclude: [5] })
    expect(parseModeLabels({ include: [3] })).toBeUndefined()
    expect(parseModeLabels({ include: ['x'], exclude: [] })).toBeUndefined()
    expect(parseModeLabels(null)).toBeUndefined()
    expect(parseModeLabels(undefined)).toBeUndefined()
  })
})

describe('hideOtherModes', () => {
  function sceneOf(): { root: THREE.Group; flag: THREE.Object3D; crate: THREE.Object3D; kit: THREE.Object3D } {
    const root = new THREE.Group()
    const named = (name: string, marks?: ModeMarks) => {
      const o = new THREE.Mesh()
      o.name = name
      if (marks) o.userData.levelupModes = marks
      root.add(o)
      return o
    }
    const crate = named('crate')
    const flag = named('flag', { include: [10] })
    const kit = new THREE.Group()
    kit.name = 'kit'
    kit.userData.levelupModes = { include: [20] }
    kit.add(new THREE.Mesh())
    root.add(kit)
    root.userData.levelupObjects = [
      { index: 0, type: 1 },
      { index: 1, type: 2, modes: { include: [10] } },
      { index: 2, type: 3, modes: { include: [20] } },
    ]
    return { root, flag, crate, kit }
  }

  it('removes the objects the mode does not create, kit roots with their pieces, and their table rows', () => {
    const { root, flag, crate, kit } = sceneOf()
    expect(hideOtherModes(root, { include: [], exclude: [] })).toBe(2)
    expect(root.children).toEqual([crate])
    expect(flag.parent).toBeNull()
    expect(kit.parent).toBeNull()
    expect(root.userData.levelupObjects).toEqual([{ index: 0, type: 1 }])
  })

  it('keeps the objects of the mode and the rows of the objects kept', () => {
    const { root } = sceneOf()
    expect(hideOtherModes(root, { include: [10], exclude: [] })).toBe(1)
    expect(root.children.map((o) => o.name)).toEqual(['crate', 'flag'])
    expect((root.userData.levelupObjects as { index: number }[]).map((o) => o.index)).toEqual([0, 1])
  })

  it('touches nothing in a scene without marks', () => {
    const root = new THREE.Group()
    root.add(new THREE.Mesh())
    root.userData.levelupObjects = [{ index: 0, type: 1 }]
    const table = root.userData.levelupObjects
    expect(hideOtherModes(root, null)).toBe(0)
    expect(root.userData.levelupObjects).toBe(table)
  })
})

// Where the lines of the builder's canvas and of the run diagram run (specs, section 8). A line goes around the steps,
// never behind one. Lines that leave the same step don't cross or share a segment, and a label sits on its own line.
//
// Dagre is given each label's size, so it keeps room for the label and a free channel through every row a line passes.
// A line runs down those channels and turns only in the empty gaps between the rows.
import type { graphlib } from "@dagrejs/dagre"

export interface Way {
  /** Where the line turns: at the height `y` it moves to `x`. The last turn goes to the target, wherever that is. */
  turns: Array<{ x: number; y: number }>
  /** The middle of the label's room, when dagre was given one. */
  label: { x: number; y: number } | null
}

export interface Line {
  id: string
  source: string
  target: string
  /** The way out of the source. */
  way: string
}

interface Point {
  x: number
  y: number
}
type Laid = Partial<Point> & { width?: number; height?: number; points: Point[] }

/** The text a label takes up on screen: `text-xs` with its padding and border. */
export function labelWidth(text: string): number {
  const pen = document.createElement("canvas").getContext("2d")!
  pen.font = `12px ${getComputedStyle(document.body).fontFamily}`
  return Math.ceil(pen.measureText(text).width) + 20
}

/** Where the handle of the `i`th of `n` ways out sits, from the step's left edge. */
export const handleAt = (i: number, n: number) => (i + 1) / (n + 1)

/**
 * The way of every line of a laid-out graph, and for every step its ways out from left to right: the order in which
 * the lines go on, so that the one that goes left also starts on the left.
 */
export function routes(g: graphlib.Graph, lines: Line[]): { ways: Map<string, Way>; order: Map<string, string[]> } {
  const rows = new Map<number, { top: number; bottom: number }>()
  const fill = (y: number, height: number) => {
    const row = rows.get(y)
    rows.set(y, { top: Math.min(row?.top ?? Infinity, y - height / 2), bottom: Math.max(row?.bottom ?? -Infinity, y + height / 2) })
  }
  for (const id of g.nodes()) fill(g.node(id).y, g.node(id).height)
  const laid = new Map(lines.map((l) => [l.id, g.edge(l.source, l.target, l.id) as unknown as Laid]))
  for (const e of laid.values()) if (e.y !== undefined && e.height) fill(e.y, e.height)
  const sorted = [...rows.entries()].sort(([a], [b]) => a - b)

  /** For each line, the column it runs down in each gap it passes; the column after the last gap is the target. */
  const plans = lines.map((line) => {
    const { points, x, y } = laid.get(line.id)!
    const start = g.node(line.source).y
    const end = g.node(line.target).y
    const gaps: Array<{ row: number; top: number; bottom: number }> = []
    const columns: number[] = []
    const rowsAt: number[] = []
    let bottom = rows.get(start)!.bottom
    let row = sorted.findIndex(([at]) => at === start)
    for (const [at, band] of sorted) {
      if (at <= start || at > end) continue
      gaps.push({ row: row++, top: bottom, bottom: band.top })
      bottom = band.bottom
      rowsAt.push(at)
      if (at === end) columns.push(g.node(line.target).x)
      else columns.push(x !== undefined && at === y ? x : points.reduce((near, p) => (Math.abs(p.y - at) < Math.abs(near.y - at) ? p : near)).x)
    }
    return { line, gaps, columns, rowsAt, label: x === undefined || y === undefined ? null : { x, y } }
  })

  /** Whether a label that has moved along its row lies on a step, another label or a line there. */
  const covers = (moved: (typeof plans)[number]) => {
    const { x, y } = moved.label!
    const { width, height } = laid.get(moved.line.id)!
    const half = width! / 2
    const onStep = g.nodes().some((id) => {
      const step = g.node(id)
      return Math.abs(step.x - x) < half + step.width / 2 && Math.abs(step.y - y) < (height! + step.height) / 2
    })
    if (onStep) return true
    return plans.some((p) => {
      if (p === moved) return false
      if (p.label?.y === y && Math.abs(p.label.x - x) < half + laid.get(p.line.id)!.width! / 2) return true
      const i = p.rowsAt.indexOf(y)
      return i >= 0 && Math.abs(p.columns[i]! - x) < half
    })
  }

  const order = new Map<string, string[]>()
  for (const source of new Set(lines.map((l) => l.source))) {
    const out = plans.filter((p) => p.line.source === source)
    const before = out.map((p) => ({ columns: [...p.columns], x: p.label?.x }))
    const left = [...out].sort((a, b) => (a.columns[0] ?? 0) - (b.columns[0] ?? 0))
    const swapped = uncross(out)
    // A label goes where its line now runs through the label's row.
    const moved = out.filter((p) => {
      if (!p.label) return false
      const x = p.columns[p.rowsAt.indexOf(p.label.y)] ?? p.label.x
      if (x === p.label.x) return false
      p.label.x = x
      return true
    })
    // Where there is no room for a label in its new place, the step's lines stay as dagre laid them, and may cross.
    const fits = !moved.some(covers)
    if (!fits)
      out.forEach((p, i) => {
        p.columns = before[i]!.columns
        if (p.label) p.label.x = before[i]!.x!
      })
    order.set(source, (fits ? swapped : left).map((p) => p.line.way))
  }
  const startOf = ({ source, way }: Line) => {
    const node = g.node(source)
    const ways = order.get(source)!
    return node.x - node.width / 2 + node.width * handleAt(ways.indexOf(way), ways.length)
  }

  // The turns of one step's lines in one gap, on their own heights: going right, the line furthest left turns lowest;
  // going left, the one furthest right. Lines to the same column turn together and join there.
  const turns = plans.map((p) => p.columns.map((x) => ({ x, y: 0 })))
  const groups = new Map<string, Array<{ plan: number; i: number; from: number; to: number; top: number; bottom: number }>>()
  plans.forEach((p, plan) => {
    let from = startOf(p.line)
    p.columns.forEach((to, i) => {
      const { row, top, bottom } = p.gaps[i]!
      turns[plan]![i]!.y = (top + bottom) / 2
      const key = `${p.line.source} ${row} ${Math.abs(to - from) < 0.5 ? "straight" : to > from ? "right" : "left"}`
      groups.set(key, [...(groups.get(key) ?? []), { plan, i, from, to, top, bottom }])
      from = to
    })
  })
  for (const [key, group] of groups) {
    const right = key.endsWith(" right")
    const columns = [...new Set([...group].sort((a, b) => (right ? a.from - b.from : b.from - a.from)).map((s) => s.to))]
    for (const s of group) turns[s.plan]![s.i]!.y = s.top + ((s.bottom - s.top) * (columns.length - columns.indexOf(s.to))) / (columns.length + 1)
  }

  return { ways: new Map(plans.map((p, i) => [p.line.id, { turns: turns[i]!, label: p.label }])), order }
}

/**
 * Keeps the lines of one step side by side all the way down: where two would swap sides further down, they swap their
 * columns above that row. Returns them from left to right.
 */
function uncross<T extends { columns: number[] }>(out: T[]): T[] {
  let below: T[] = []
  for (let i = Math.max(...out.map((p) => p.columns.length)) - 1; i >= 0; i--) {
    // A line that ends in this row stays at its step; the others share out the places they have here.
    const passing = below.filter((p) => p.columns.length > i + 1)
    const places = passing.map((p) => p.columns[i]!).sort((a, b) => a - b)
    passing.forEach((p, at) => (p.columns[i] = places[at]!))
    const ending = out.filter((p) => p.columns.length === i + 1)
    below = [...passing, ...ending].sort((a, b) => a.columns[i]! - b.columns[i]!)
  }
  // A line that goes back up a loop passes no row, and is drawn all the same.
  return [...below, ...out.filter((p) => p.columns.length === 0)]
}

const RADIUS = 8

/** The path between a line's two ends along its way, with rounded corners. */
export function drawWay(way: Way, sourceX: number, sourceY: number, targetX: number, targetY: number): string {
  const points: Array<[number, number]> = [[sourceX, sourceY]]
  let x = sourceX
  way.turns.forEach((turn, i) => {
    const next = i === way.turns.length - 1 ? targetX : turn.x
    if (Math.abs(next - x) > 0.5) points.push([x, turn.y], [next, turn.y])
    x = next
  })
  points.push([targetX, targetY])

  let path = `M ${sourceX} ${sourceY}`
  for (let i = 1; i < points.length - 1; i++) {
    const [px, py] = points[i - 1]!
    const [cx, cy] = points[i]!
    const [nx, ny] = points[i + 1]!
    const r = Math.min(RADIUS, Math.hypot(cx - px, cy - py) / 2, Math.hypot(nx - cx, ny - cy) / 2)
    const toward = (ax: number, ay: number) => {
      const length = Math.hypot(ax - cx, ay - cy) || 1
      return `${cx + ((ax - cx) / length) * r} ${cy + ((ay - cy) / length) * r}`
    }
    path += ` L ${toward(px, py)} Q ${cx} ${cy} ${toward(nx, ny)}`
  }
  return `${path} L ${targetX} ${targetY}`
}

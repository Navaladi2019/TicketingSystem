// Lines that go round the steps (TICK-1970, Build 8), for the builder's canvas and the run diagram. Dagre keeps a free
// channel through every row a line passes; the line runs down those channels and turns only in the gaps between rows.
import type { graphlib } from "@dagrejs/dagre"

export interface Way {
  /** The bottom of the row the line starts in, and the top of the row it ends in. */
  from: number
  to: number
  /** The rows in between, and where the line passes through each. */
  via: Array<{ top: number; bottom: number; x: number }>
}

/** The way of one line of a laid-out graph. */
export function wayRound(g: graphlib.Graph, source: string, target: string, name: string): Way {
  const rows = new Map<number, { top: number; bottom: number }>()
  for (const id of g.nodes()) {
    const { y, height } = g.node(id)
    const row = rows.get(y)
    rows.set(y, { top: Math.min(row?.top ?? Infinity, y - height / 2), bottom: Math.max(row?.bottom ?? -Infinity, y + height / 2) })
  }
  const start = g.node(source).y
  const end = g.node(target).y
  const { points } = g.edge(source, target, name) as unknown as { points: Array<{ x: number; y: number }> }
  const via = [...rows.entries()]
    .filter(([y]) => y > start && y < end)
    .sort(([a], [b]) => a - b)
    .map(([y, row]) => ({ ...row, x: points.reduce((near, p) => (Math.abs(p.y - y) < Math.abs(near.y - y) ? p : near)).x }))
  return { from: rows.get(start)!.bottom, to: rows.get(end)!.top, via }
}

const RADIUS = 8

/** The path between a line's two ends along its way, with rounded corners, and where its label goes. */
export function drawWay(way: Way, sourceX: number, sourceY: number, targetX: number, targetY: number): [path: string, labelX: number, labelY: number] {
  const points: Array<[number, number]> = [[sourceX, sourceY]]
  let x = sourceX
  let bottom = way.from
  let label: [number, number] | undefined
  const turn = (next: number, top: number) => {
    const gap = (bottom + top) / 2
    label ??= [(x + next) / 2, gap]
    if (Math.abs(next - x) > 0.5) points.push([x, gap], [next, gap])
    x = next
  }
  for (const row of way.via) {
    turn(row.x, row.top)
    bottom = row.bottom
  }
  turn(targetX, way.to)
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
  return [`${path} L ${targetX} ${targetY}`, label![0], label![1]]
}

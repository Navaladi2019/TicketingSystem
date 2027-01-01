// Admin / Workflow builder / Canvas (Stitch e8d0989f9663482b88e05016247c6497, New workflow). The one file that imports
// @xyflow/react and @dagrejs/dagre (ADR-024 D2). Layout is automatic, so nothing is dragged into place; a line is made
// by dragging from a way out to a step. React Flow's attribution link stays.
import * as React from "react"
import dagre, { type graphlib } from "@dagrejs/dagre"
import { Background, BaseEdge, EdgeLabelRenderer, Handle, MarkerType, Position, ReactFlow, ReactFlowProvider, useReactFlow, useUpdateNodeInternals, useViewportStore, type Edge, type EdgeProps, type Node, type NodeProps } from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import { CheckIcon, CircleAlertIcon, CircleHelpIcon, CirclePlayIcon, CircleStopIcon, HourglassIcon, PlusIcon, TriangleAlertIcon, ZapIcon } from "lucide-react"

import type { Translate } from "~/i18n/i18n"
import { lineId, type Mark, type MarkKind } from "~/runs/diagram"
import { drawWay, handleAt, labelWidth, routes, type Line as Routed, type Way } from "./lines"
import { allowedTargets, findStep, isLocked, targetOf, waysOut, type Ref, type WorkflowBody } from "./model"
import { AddStepMenu, lineName, StepIcon, stepName, typeName, wayName } from "./parts"
import { StepProblem, type ViewProps } from "./WorkflowOutline"

export interface CanvasHandle {
  zoomIn(): void
  zoomOut(): void
  fit(): void
}

const STEP = { width: 240, height: 72 }
/** A step with a problem has room for it below. */
const MARKED = { width: 240, height: 112 }
/** A way out that leads nowhere yet: the "+" at the end of its line. */
const OPEN = { width: 180, height: 44 }
const TRIGGER = "trigger"
/** Room kept around the diagram, and around the selected step. */
const MARGIN = 24
// Only "Fit to view" shrinks the diagram.
const FIT = { maxZoom: 1, padding: `${MARGIN}px` as const }
/** The border-strong token: lines and arrowheads need 3:1 on the canvas (WCAG 2.2, 1.4.11). */
const LINE = "var(--input)"

type Shared = ViewProps & { onConnect(ref: Ref, to: string): void }
const Ctx = React.createContext<Shared | null>(null)
const useShared = () => React.useContext(Ctx)!

const handle = "size-3! border-border! bg-background!"

function AddButton({ refTo, text }: { refTo: Ref; text?: string }) {
  const { t, body, labels, types, onAdd } = useShared()
  return (
    <span className="nodrag nopan pointer-events-auto flex items-center gap-2">
      <AddStepMenu
        t={t}
        body={body}
        refTo={refTo}
        types={types}
        onAdd={onAdd}
        label={lineName(t, body, labels, refTo)}
        // Drawn at 24px with a 44px hit area (specs, "Targets").
        trigger={
          <button type="button" className="relative flex size-6 items-center justify-center rounded-full border bg-card text-muted-foreground after:absolute after:-inset-2.5 hover:bg-accent disabled:opacity-40">
            <PlusIcon aria-hidden="true" className="size-3.5" />
          </button>
        }
      />
      {text ? <span className="text-sm">{text}</span> : null}
    </span>
  )
}

function StepNode({ id, data }: NodeProps<Node<{ key: string; ways?: string[] }>>) {
  const { t, body, labels, trigger, selected, onSelect, problems, rules } = useShared()
  const step = data.key === "" ? undefined : findStep(body, data.key)
  const problem = step ? problems[step.key] : undefined
  const ways = data.ways ?? []
  // The handles move when the layout puts the lines in another order, and React Flow has to measure them again.
  const measure = useUpdateNodeInternals()
  React.useEffect(() => measure(id), [ways.join(), measure, id])
  return (
    <>
      {step ? <Handle type="target" position={Position.Top} className={handle} /> : null}
      <button
        type="button"
        data-step-key={data.key}
        aria-current={selected === data.key}
        onClick={() => onSelect(data.key)}
        style={problem ? MARKED : STEP}
        className={`nodrag flex items-center gap-3 overflow-hidden rounded-lg border bg-card px-4 text-left aria-[current=true]:border-primary aria-[current=true]:ring-1 aria-[current=true]:ring-primary ${problem ? "border-2 border-destructive" : ""}`}
      >
        {step ? <StepIcon type={step.type} /> : <ZapIcon aria-hidden="true" className="size-4 shrink-0" />}
        <span className="flex min-w-0 flex-col">
          <span className="line-clamp-2 text-sm font-medium">{step ? stepName(labels, step.key) : trigger}</span>
          <span className="text-xs text-muted-foreground">{step ? typeName(t, step.type) : t("admin.wf.trigger.starts")}</span>
          <StepProblem text={problem} clamp />
        </span>
      </button>
      {ways.map((way, i) => {
        // The line still starts here, but a dot would look like something to drag.
        const locked = isLocked(body, { from: data.key || null, way }, rules)
        return <Handle key={way} id={way} type="source" position={Position.Bottom} isConnectable={!locked} style={{ left: `${handleAt(i, ways.length) * 100}%` }} className={locked ? `${handle} opacity-0` : handle} />
      })}
    </>
  )
}

function OpenNode({ data }: NodeProps<Node<{ ref: Ref }>>) {
  const { t } = useShared()
  return (
    <div style={{ width: OPEN.width, height: OPEN.height }} className="flex items-center justify-center">
      <Handle type="target" position={Position.Top} isConnectable={false} className="opacity-0" />
      <AddButton refTo={data.ref} {...(data.ref.from === null ? { text: t("admin.wf.add.first") } : {})} />
    </div>
  )
}

function LineEdge({ id, sourceX, sourceY, targetX, targetY, markerEnd, data }: EdgeProps<Edge<{ ref: Ref; label: string; open: boolean; way: Way }>>) {
  const { body, rules } = useShared()
  if (!data) return null
  const { turns, label } = data.way
  return (
    <>
      <BaseEdge id={id} path={drawWay({ turns, label }, sourceX, sourceY, targetX, targetY)} {...(markerEnd ? { markerEnd } : {})} />
      {label ? (
        <EdgeLabelRenderer>
          <div data-line={id} className="absolute flex flex-col items-center gap-1" style={{ transform: `translate(-50%, -50%) translate(${label.x}px, ${label.y}px)` }}>
            {data.label ? <span className="rounded-full border bg-card px-2 text-xs whitespace-nowrap">{data.label}</span> : null}
            {data.open || isLocked(body, data.ref, rules) ? null : <AddButton refTo={data.ref} />}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  )
}

const nodeTypes = { step: StepNode, open: OpenNode }
const edgeTypes = { line: LineEdge }

/** The room a line's label and "+" need: the "+" is 24px with a 44px target, 4px below the label. */
function labelRoom(label: string, button: boolean) {
  if (!label && !button) return {}
  return { width: Math.max(label ? labelWidth(label) : 0, button ? 44 : 0), height: (label ? 18 : 0) + (label && button ? 4 : 0) + (button ? 24 : 0), labelpos: "c" as const }
}

/** Lays the graph out, gives every line its way and every step its ways out from left to right. */
function layout(g: graphlib.Graph, nodes: Node[], edges: Edge[]) {
  dagre.layout(g)
  for (const n of nodes) {
    const at = g.node(n.id)
    n.position = { x: at.x - at.width / 2, y: at.y - at.height / 2 }
  }
  const lines: Routed[] = edges.map((e) => ({ id: e.id, source: e.source, target: e.target, way: e.sourceHandle! }))
  const { ways, order } = routes(g, lines)
  for (const e of edges) e.data = { ...e.data, way: ways.get(e.id)! }
  for (const n of nodes) n.data = { ...n.data, ways: order.get(n.id) ?? [] }
}

function graph({ t, body, problems, rules }: ViewProps): { nodes: Node[]; edges: Edge[] } {
  const nodes: Node[] = []
  const edges: Edge[] = []
  const g = new dagre.graphlib.Graph({ multigraph: true })
  // With the room of a "+" (24px) on every line, a plain gap is 80px.
  g.setGraph({ rankdir: "TB", nodesep: 48, ranksep: 56 })
  g.setDefaultEdgeLabel(() => ({}))
  const add = (id: string, size: typeof STEP, node: Omit<Node, "id" | "position">) => {
    g.setNode(id, { ...size })
    nodes.push({ id, position: { x: 0, y: 0 }, ...size, style: { pointerEvents: "all" }, ...node })
  }
  add(TRIGGER, STEP, { type: "step", data: { key: "" } })
  for (const s of body.steps) add(`step:${s.key}`, problems[s.key] ? MARKED : STEP, { type: "step", data: { key: s.key } })
  const line = (source: string, ref: Ref) => {
    const to = targetOf(body, ref)
    const open = !to || !findStep(body, to)
    const id = `${source}/${ref.way}`
    const target = open ? `open:${id}` : `step:${to}`
    if (open) add(target, OPEN, { type: "open", data: { ref } })
    const step = ref.from ? findStep(body, ref.from) : undefined
    const plain = !step || (step.type !== "timer" && waysOut(step).length === 1)
    const label = plain ? "" : wayName(t, body, ref)
    g.setEdge(source, target, labelRoom(label, !open && !isLocked(body, ref, rules)), id)
    edges.push({
      id,
      source,
      sourceHandle: ref.way,
      target,
      type: "line",
      data: { ref, label, open },
      ...(open ? {} : { markerEnd: { type: MarkerType.ArrowClosed } }),
    })
  }
  line(TRIGGER, { from: null, way: "start" })
  // Dagre places the later line to the left: added last to first, "If yes" sits left, under its own handle.
  for (const s of body.steps) for (const w of [...waysOut(s)].reverse()) line(`step:${s.key}`, { from: s.key, way: w.id })
  layout(g, nodes, edges)
  return { nodes, edges }
}

/** How far to move a span so that it sits inside the view with the margin; 0 when it already does. */
function shift(from: number, size: number, view: number, near = MARGIN): number {
  if (from < near) return near - from
  const over = from + size - (view - MARGIN)
  // Never past the near edge, for a span larger than the view.
  return over > 0 ? -Math.min(over, from - near) : 0
}

const Flow = React.forwardRef<CanvasHandle, Shared>(function Flow(props, ref) {
  const flow = useReactFlow()
  React.useImperativeHandle(ref, () => ({ zoomIn: () => void flow.zoomIn(), zoomOut: () => void flow.zoomOut(), fit: () => void flow.fitView(FIT) }), [flow])
  const { nodes, edges } = React.useMemo(() => graph(props), [props.t, props.body, props.rules, JSON.stringify(props.problems)])
  const width = useViewportStore((state) => state.width)
  const height = useViewportStore((state) => state.height)
  // Opens at 100% with the start centred near the top, however large the diagram is.
  const opened = React.useRef(false)
  React.useEffect(() => {
    const start = nodes.find((n) => n.id === TRIGGER)
    if (opened.current || !width || !start) return
    opened.current = true
    void flow.setViewport({ x: width / 2 - start.position.x - STEP.width / 2, y: MARGIN - start.position.y, zoom: 1 })
  }, [width, nodes])
  // The selected (or just added) step is moved into view only when it is cut off, at the zoom the person chose.
  React.useEffect(() => {
    if (!opened.current || props.selected === null) return
    const node = nodes.find((n) => n.id === (props.selected === "" ? TRIGGER : `step:${props.selected}`))
    if (!node) return
    const { x, y, zoom } = flow.getViewport()
    const dx = shift(x + node.position.x * zoom, STEP.width * zoom, width)
    const dy = shift(y + node.position.y * zoom, STEP.height * zoom, height)
    if (dx || dy) void flow.setViewport({ x: x + dx, y: y + dy, zoom })
  }, [props.selected, nodes, width, height])
  const lineOf = (source: string | null, way: string | null | undefined): Ref | null =>
    source && way ? { from: source === TRIGGER ? null : source.slice(5), way } : null
  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      defaultMarkerColor={LINE}
      minZoom={0.1}
      nodesDraggable={false}
      nodesFocusable={false}
      edgesFocusable={false}
      elementsSelectable={false}
      deleteKeyCode={null}
      isValidConnection={(c) => {
        const from = lineOf(c.source, c.sourceHandle)
        return !!from && !!c.target?.startsWith("step:") && allowedTargets(props.body, from).includes(c.target.slice(5))
      }}
      onConnect={(c) => {
        const from = lineOf(c.source, c.sourceHandle)
        if (from && c.target.startsWith("step:")) props.onConnect(from, c.target.slice(5))
      }}
    >
      <Background gap={20} />
    </ReactFlow>
  )
})

export const WorkflowCanvas = React.forwardRef<CanvasHandle, Shared>(function WorkflowCanvas(props, ref) {
  return (
    <div role="region" aria-label={props.t("admin.wf.builder.canvasLabel")} className="h-[calc(100dvh-16rem)] min-h-[32rem] bg-muted/40 [--xy-edge-stroke:var(--input)] [&_[class*=attribution]_a]:text-foreground!">
      <Ctx.Provider value={props}>
        <ReactFlowProvider>
          <Flow ref={ref} {...props} />
        </ReactFlowProvider>
      </Ctx.Provider>
    </div>
  )
})

// ---- Read-only, with a run's statuses (Admin / Workflow run / Diagram; specs 2a) ----

export interface RunCanvasProps {
  t: Translate
  body: WorkflowBody
  labels: Record<string, string>
  /** What starts the workflow, on the first node. */
  trigger: string
  marks: Map<string, Mark>
  /** lineId of each line the run took. */
  taken: Set<string>
  /** The step the run is on, "" for the trigger. */
  current: string
  label: string
}

/** Every node has room for a status line, so a step without one is laid out like any other. */
const RUN_STEP = { width: 240, height: 104 }
/** Room for the zoom buttons over the top of the run diagram. */
const CONTROLS = 70

const KIND: Record<MarkKind, { box: string; words: string; icon: typeof CheckIcon }> = {
  done: { box: "", words: "text-muted-foreground", icon: CheckIcon },
  finished: { box: "", words: "text-muted-foreground", icon: CheckIcon },
  running: { box: "border-2 border-primary bg-nava-accent-subtle/50", words: "font-semibold text-primary", icon: CirclePlayIcon },
  waiting: { box: "border-2 border-primary bg-nava-accent-subtle/50", words: "font-semibold text-primary", icon: HourglassIcon },
  failed: { box: "border-2 border-nava-danger bg-nava-danger-subtle", words: "font-semibold text-nava-danger", icon: CircleAlertIcon },
  stopped: { box: "border-2 border-foreground bg-muted", words: "font-semibold", icon: CircleStopIcon },
  attention: { box: "border-2 border-nava-warning-border bg-nava-warning-subtle", words: "font-semibold text-nava-warning", icon: TriangleAlertIcon },
  unknown: { box: "border-2 border-foreground bg-muted", words: "font-semibold", icon: CircleHelpIcon },
}

type RunShared = RunCanvasProps & { active: string; onFocus(key: string): void; onKeyDown(event: React.KeyboardEvent, key: string): void }
const RunCtx = React.createContext<RunShared | null>(null)

function RunNode({ data }: NodeProps<Node<{ key: string; ways?: string[] }>>) {
  const { t, body, labels, trigger, marks, active, onFocus, onKeyDown } = React.useContext(RunCtx)!
  const step = data.key === "" ? undefined : findStep(body, data.key)
  const mark = step ? marks.get(step.key) : undefined
  const look = mark ? KIND[mark.kind] : undefined
  const name = step ? stepName(labels, step.key) : trigger
  const type = step ? typeName(t, step.type) : t("admin.wf.trigger.starts")
  const ways = data.ways ?? []
  return (
    <>
      {step ? <Handle type="target" position={Position.Top} isConnectable={false} className="opacity-0" /> : null}
      <div
        role="group"
        aria-label={[name, type, ...(mark ? [mark.spoken] : [])].join(", ")}
        data-step-key={data.key}
        tabIndex={active === data.key ? 0 : -1}
        onFocus={() => onFocus(data.key)}
        onKeyDown={(event) => onKeyDown(event, data.key)}
        style={RUN_STEP}
        className={`flex items-center gap-3 overflow-hidden rounded-lg border bg-card px-4 text-left outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring ${look?.box ?? ""}`}
      >
        {step ? <StepIcon type={step.type} /> : <ZapIcon aria-hidden="true" className="size-4 shrink-0" />}
        <span className="flex min-w-0 flex-col">
          <span className="line-clamp-2 text-sm font-medium">{name}</span>
          <span className="text-xs text-muted-foreground">{type}</span>
          {mark && look ? (
            <span className={`mt-1 flex items-center gap-1 text-xs ${look.words}`}>
              <look.icon aria-hidden="true" className="size-3.5 shrink-0" />
              <span className="line-clamp-2">{mark.text}</span>
            </span>
          ) : null}
        </span>
      </div>
      {ways.map((way, i) => (
        <Handle key={way} id={way} type="source" position={Position.Bottom} isConnectable={false} style={{ left: `${handleAt(i, ways.length) * 100}%` }} className="opacity-0" />
      ))}
    </>
  )
}

function RunEdge({ id, sourceX, sourceY, targetX, targetY, markerEnd, data }: EdgeProps<Edge<{ label: string; taken: boolean; way: Way }>>) {
  const { label } = data!.way
  const path = drawWay(data!.way, sourceX, sourceY, targetX, targetY)
  return (
    <>
      <BaseEdge id={id} path={path} {...(markerEnd ? { markerEnd } : {})} style={data?.taken ? { stroke: "var(--foreground)", strokeWidth: 2 } : { stroke: LINE, strokeDasharray: "6 4" }} />
      {data?.label && label ? (
        <EdgeLabelRenderer>
          <span data-line={id} className="absolute rounded-full border bg-card px-2 text-xs whitespace-nowrap" style={{ transform: `translate(-50%, -50%) translate(${label.x}px, ${label.y}px)` }}>
            {data.label}
          </span>
        </EdgeLabelRenderer>
      ) : null}
    </>
  )
}

const runNodeTypes = { step: RunNode }
const runEdgeTypes = { line: RunEdge }

interface Line {
  from: string
  to: string
  taken: boolean
}

function runGraph({ t, body, taken }: RunCanvasProps): { nodes: Node[]; edges: Edge[]; lines: Line[] } {
  const nodes: Node[] = []
  const edges: Edge[] = []
  const lines: Line[] = []
  const g = new dagre.graphlib.Graph({ multigraph: true })
  g.setGraph({ rankdir: "TB", nodesep: 40, ranksep: 64 })
  g.setDefaultEdgeLabel(() => ({}))
  const id = (key: string) => (key === "" ? TRIGGER : `step:${key}`)
  for (const key of ["", ...body.steps.map((s) => s.key)]) {
    g.setNode(id(key), { ...RUN_STEP })
    nodes.push({ id: id(key), type: "step", data: { key }, position: { x: 0, y: 0 }, ...RUN_STEP, style: { pointerEvents: "all" } })
  }
  const line = (from: string, ref: Ref) => {
    const to = targetOf(body, ref)
    if (!to || !findStep(body, to)) return
    const name = lineId(ref.from, ref.way)
    const was = taken.has(name)
    lines.push({ from, to, taken: was })
    const step = ref.from ? findStep(body, ref.from) : undefined
    const plain = !step || (step.type !== "timer" && waysOut(step).length === 1)
    const label = plain ? "" : wayName(t, body, ref)
    g.setEdge(id(from), id(to), labelRoom(label, false), name)
    edges.push({
      id: name,
      source: id(from),
      sourceHandle: ref.way,
      target: id(to),
      type: "line",
      className: was ? "nava-taken" : "nava-not-taken",
      data: { label, taken: was },
      markerEnd: { type: MarkerType.ArrowClosed, color: was ? "var(--foreground)" : LINE },
    })
  }
  line("", { from: null, way: "start" })
  for (const s of body.steps) for (const w of [...waysOut(s)].reverse()) line(s.key, { from: s.key, way: w.id })
  layout(g, nodes, edges)
  return { nodes, edges, lines }
}

/** The step an arrow key goes to: down and up follow a line, the one the run took first; left and right go between the
 * steps that share a line's start. */
function neighbour(nodes: Node[], lines: Line[], key: string, arrow: string): string | undefined {
  const x = (k: string) => nodes.find((n) => (n.data as { key: string }).key === k)!.position.x
  const first = (found: Line[]) => found.find((l) => l.taken) ?? found[found.length - 1]
  // `lines` holds a step's ways last to first, so the last one found is the first way out.
  if (arrow === "ArrowDown") return first(lines.filter((l) => l.from === key))?.to
  if (arrow === "ArrowUp") return first(lines.filter((l) => l.to === key))?.from
  const parent = first(lines.filter((l) => l.to === key))?.from
  const row = [...new Set(lines.filter((l) => l.from === parent).map((l) => l.to))].sort((a, b) => x(a) - x(b))
  const at = row.indexOf(key)
  return arrow === "ArrowLeft" ? row[at - 1] : arrow === "ArrowRight" ? row[at + 1] : undefined
}

const RunFlow = React.forwardRef<CanvasHandle, RunCanvasProps>(function RunFlow(props, ref) {
  const flow = useReactFlow()
  React.useImperativeHandle(ref, () => ({ zoomIn: () => void flow.zoomIn(), zoomOut: () => void flow.zoomOut(), fit: () => void flow.fitView(FIT) }), [flow])
  const { nodes, edges, lines } = React.useMemo(() => runGraph(props), [props.t, props.body, [...props.taken].join()])
  const width = useViewportStore((state) => state.width)
  const height = useViewportStore((state) => state.height)
  const [active, setActive] = React.useState(props.current)
  const box = React.useRef<HTMLDivElement>(null)
  // Fitted when the whole diagram fits at 100%; any smaller and its 12px text would be too small, so it opens at 100%
  // on the step the run is on.
  const opened = React.useRef(false)
  React.useEffect(() => {
    if (opened.current || !width || !height) return
    opened.current = true
    const fits = (from: number, to: number, view: number) => to - from + 2 * MARGIN <= view
    const xs = nodes.map((n) => n.position.x)
    const ys = nodes.map((n) => n.position.y)
    const left = Math.min(...xs)
    const right = Math.max(...xs) + RUN_STEP.width
    const across = fits(left, right, width)
    if (across && fits(Math.min(...ys), Math.max(...ys) + RUN_STEP.height, height)) return void flow.fitView(FIT)
    const node = nodes.find((n) => (n.data as { key: string }).key === props.current) ?? nodes[0]!
    // The whole diagram across where its width fits, so no branch is cut off; else the step.
    void flow.setCenter(across ? (left + right) / 2 : node.position.x + RUN_STEP.width / 2, node.position.y + RUN_STEP.height / 2, { zoom: 1 })
  }, [width, height, nodes])
  const onKeyDown = (event: React.KeyboardEvent, key: string) => {
    if (!event.key.startsWith("Arrow")) return
    event.preventDefault()
    const next = neighbour(nodes, lines, key, event.key)
    const node = nodes.find((n) => (n.data as { key: string }).key === next)
    if (next === undefined || !node) return
    box.current?.querySelector<HTMLElement>(`[data-step-key="${CSS.escape(next)}"]`)?.focus({ preventScroll: true })
    const { x, y, zoom } = flow.getViewport()
    const dx = shift(x + node.position.x * zoom, RUN_STEP.width * zoom, width)
    const dy = shift(y + node.position.y * zoom, RUN_STEP.height * zoom, height, CONTROLS)
    if (dx || dy) void flow.setViewport({ x: x + dx, y: y + dy, zoom })
  }
  return (
    <div ref={box} className="h-full">
      <RunCtx.Provider value={{ ...props, active, onFocus: setActive, onKeyDown }}>
        <ReactFlow nodes={nodes} edges={edges} nodeTypes={runNodeTypes} edgeTypes={runEdgeTypes} minZoom={0.1} nodesDraggable={false} nodesConnectable={false} nodesFocusable={false} edgesFocusable={false} elementsSelectable={false} deleteKeyCode={null} disableKeyboardA11y>
          <Background gap={20} />
        </ReactFlow>
      </RunCtx.Provider>
    </div>
  )
})

/** The canvas of the builder, read-only: nothing to add, drag, connect or open. */
export const RunCanvas = React.forwardRef<CanvasHandle, RunCanvasProps>(function RunCanvas(props, ref) {
  return (
    <div role="region" aria-label={props.label} className="h-[calc(100dvh-16rem)] min-h-[32rem] bg-muted/40 [&_[class*=attribution]_a]:text-foreground!">
      <ReactFlowProvider>
        <RunFlow ref={ref} {...props} />
      </ReactFlowProvider>
    </div>
  )
})

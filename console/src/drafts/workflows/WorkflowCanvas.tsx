// Admin / Workflow builder / Canvas (Stitch e8d0989f9663482b88e05016247c6497, New workflow). The one file that imports
// @xyflow/react and @dagrejs/dagre (ADR-024 D2). Layout is automatic, so nothing is dragged into place; a line is made
// by dragging from a way out to a step. React Flow's attribution link stays.
import * as React from "react"
import dagre from "@dagrejs/dagre"
import { Background, BaseEdge, EdgeLabelRenderer, getSmoothStepPath, Handle, MarkerType, Position, ReactFlow, ReactFlowProvider, useReactFlow, useViewportStore, type Edge, type EdgeProps, type Node, type NodeProps } from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import { PlusIcon, ZapIcon } from "lucide-react"

import { allowedTargets, findStep, isLocked, targetOf, waysOut, type Ref } from "./model"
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

function StepNode({ data }: NodeProps<Node<{ key: string }>>) {
  const { t, body, labels, trigger, selected, onSelect, problems, rules } = useShared()
  const step = data.key === "" ? undefined : findStep(body, data.key)
  const problem = step ? problems[step.key] : undefined
  const ways = data.key === "" ? ["start"] : step ? waysOut(step).map((w) => w.id) : []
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
          <span className="text-xs text-muted-foreground">{step ? typeName(t, step.type) : t("drafts.wf.trigger.starts")}</span>
          <StepProblem text={problem} clamp />
        </span>
      </button>
      {ways.map((way, i) => {
        // The line still starts here, but a dot would look like something to drag.
        const locked = isLocked(body, { from: data.key || null, way }, rules)
        return <Handle key={way} id={way} type="source" position={Position.Bottom} isConnectable={!locked} style={{ left: `${((i + 1) * 100) / (ways.length + 1)}%` }} className={locked ? `${handle} opacity-0` : handle} />
      })}
    </>
  )
}

function OpenNode({ data }: NodeProps<Node<{ ref: Ref }>>) {
  const { t } = useShared()
  return (
    <div style={{ width: OPEN.width, height: OPEN.height }} className="flex items-center justify-center">
      <Handle type="target" position={Position.Top} isConnectable={false} className="opacity-0" />
      <AddButton refTo={data.ref} {...(data.ref.from === null ? { text: t("drafts.wf.add.first") } : {})} />
    </div>
  )
}

function LineEdge({ id, sourceX, sourceY, targetX, targetY, markerEnd, data }: EdgeProps<Edge<{ ref: Ref; label: string; open: boolean }>>) {
  const { body, rules } = useShared()
  const [path, labelX, labelY] = getSmoothStepPath({ sourceX, sourceY, sourcePosition: Position.Bottom, targetX, targetY, targetPosition: Position.Top })
  if (!data) return null
  return (
    <>
      <BaseEdge id={id} path={path} {...(markerEnd ? { markerEnd } : {})} />
      <EdgeLabelRenderer>
        <div className="absolute flex flex-col items-center gap-1" style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}>
          {data.label ? <span className="rounded-full border bg-card px-2 text-xs">{data.label}</span> : null}
          {data.open || isLocked(body, data.ref, rules) ? null : <AddButton refTo={data.ref} />}
        </div>
      </EdgeLabelRenderer>
    </>
  )
}

const nodeTypes = { step: StepNode, open: OpenNode }
const edgeTypes = { line: LineEdge }

function graph({ t, body, problems }: ViewProps): { nodes: Node[]; edges: Edge[] } {
  const nodes: Node[] = []
  const edges: Edge[] = []
  const g = new dagre.graphlib.Graph({ multigraph: true })
  g.setGraph({ rankdir: "TB", nodesep: 48, ranksep: 80 })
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
    g.setEdge(source, target, {}, id)
    const step = ref.from ? findStep(body, ref.from) : undefined
    const plain = !step || (step.type !== "timer" && waysOut(step).length === 1)
    edges.push({
      id,
      source,
      sourceHandle: ref.way,
      target,
      type: "line",
      data: { ref, label: plain ? "" : wayName(t, body, ref), open },
      ...(open ? {} : { markerEnd: { type: MarkerType.ArrowClosed } }),
    })
  }
  line(TRIGGER, { from: null, way: "start" })
  // Dagre places the later line to the left: added last to first, "If yes" sits left, under its own handle.
  for (const s of body.steps) for (const w of [...waysOut(s)].reverse()) line(`step:${s.key}`, { from: s.key, way: w.id })
  dagre.layout(g)
  return {
    nodes: nodes.map((n) => {
      const at = g.node(n.id)
      return { ...n, position: { x: at.x - at.width / 2, y: at.y - at.height / 2 } }
    }),
    edges,
  }
}

/** How far to move a span so that it sits inside the view with the margin; 0 when it already does. */
function shift(from: number, size: number, view: number): number {
  if (from < MARGIN) return MARGIN - from
  const over = from + size - (view - MARGIN)
  // Never past the near edge, for a span larger than the view.
  return over > 0 ? -Math.min(over, from - MARGIN) : 0
}

const Flow = React.forwardRef<CanvasHandle, Shared>(function Flow(props, ref) {
  const flow = useReactFlow()
  React.useImperativeHandle(ref, () => ({ zoomIn: () => void flow.zoomIn(), zoomOut: () => void flow.zoomOut(), fit: () => void flow.fitView(FIT) }), [flow])
  const { nodes, edges } = React.useMemo(() => graph(props), [props.t, props.body, JSON.stringify(props.problems)])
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
    <div role="region" aria-label={props.t("drafts.wf.builder.canvasLabel")} className="h-[calc(100dvh-16rem)] min-h-[32rem] bg-muted/40 [--xy-edge-stroke:var(--input)] [&_[class*=attribution]_a]:text-foreground!">
      <Ctx.Provider value={props}>
        <ReactFlowProvider>
          <Flow ref={ref} {...props} />
        </ReactFlowProvider>
      </Ctx.Provider>
    </div>
  )
})

// Admin / Workflow builder / Canvas (Stitch e8d0989f9663482b88e05016247c6497, New workflow). The one file that imports
// @xyflow/react and @dagrejs/dagre (ADR-024 D2). Layout is automatic, so nothing is dragged into place; a line is made
// by dragging from a way out to a step. React Flow's attribution link stays.
import * as React from "react"
import dagre from "@dagrejs/dagre"
import { Background, BaseEdge, EdgeLabelRenderer, getSmoothStepPath, Handle, MarkerType, Position, ReactFlow, ReactFlowProvider, useReactFlow, type Edge, type EdgeProps, type Node, type NodeProps } from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import { PlusIcon, ZapIcon } from "lucide-react"

import { allowedTargets, findStep, targetOf, waysOut, type Ref } from "./model"
import { AddStepMenu, lineName, StepIcon, stepName, typeName, wayName } from "./parts"
import type { ViewProps } from "./WorkflowOutline"

export interface CanvasHandle {
  zoomIn(): void
  zoomOut(): void
  fit(): void
}

const STEP = { width: 240, height: 72 }
/** A way out that leads nowhere yet: the "+" at the end of its line. */
const OPEN = { width: 180, height: 44 }
const TRIGGER = "trigger"
const FIT = { maxZoom: 1, padding: 0.1 }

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
          <button type="button" className="relative flex size-6 items-center justify-center rounded-full border bg-background text-muted-foreground after:absolute after:-inset-2.5 hover:bg-accent disabled:opacity-40">
            <PlusIcon aria-hidden="true" className="size-3.5" />
          </button>
        }
      />
      {text ? <span className="text-sm">{text}</span> : null}
    </span>
  )
}

function StepNode({ data }: NodeProps<Node<{ key: string }>>) {
  const { t, body, labels, trigger, selected, onSelect } = useShared()
  const step = data.key === "" ? undefined : findStep(body, data.key)
  const ways = data.key === "" ? ["start"] : step ? waysOut(step).map((w) => w.id) : []
  return (
    <>
      {step ? <Handle type="target" position={Position.Top} className={handle} /> : null}
      <button
        type="button"
        data-step-key={data.key}
        aria-current={selected === data.key}
        onClick={() => onSelect(data.key)}
        style={{ width: STEP.width, height: STEP.height }}
        className="nodrag flex items-center gap-3 overflow-hidden rounded-lg border bg-background px-4 text-left aria-[current=true]:border-primary aria-[current=true]:ring-1 aria-[current=true]:ring-primary"
      >
        {step ? <StepIcon type={step.type} /> : <ZapIcon aria-hidden="true" className="size-4 shrink-0" />}
        <span className="flex min-w-0 flex-col">
          <span className="line-clamp-2 text-sm font-medium">{step ? stepName(labels, step.key) : trigger}</span>
          <span className="text-xs text-muted-foreground">{step ? typeName(t, step.type) : t("drafts.wf.trigger.starts")}</span>
        </span>
      </button>
      {ways.map((way, i) => (
        <Handle key={way} id={way} type="source" position={Position.Bottom} style={{ left: `${((i + 1) * 100) / (ways.length + 1)}%` }} className={handle} />
      ))}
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
  const [path, labelX, labelY] = getSmoothStepPath({ sourceX, sourceY, sourcePosition: Position.Bottom, targetX, targetY, targetPosition: Position.Top })
  if (!data) return null
  return (
    <>
      <BaseEdge id={id} path={path} {...(markerEnd ? { markerEnd } : {})} />
      <EdgeLabelRenderer>
        <div className="absolute flex flex-col items-center gap-1" style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}>
          {data.label ? <span className="rounded-full border bg-background px-2 text-xs">{data.label}</span> : null}
          {data.open ? null : <AddButton refTo={data.ref} />}
        </div>
      </EdgeLabelRenderer>
    </>
  )
}

const nodeTypes = { step: StepNode, open: OpenNode }
const edgeTypes = { line: LineEdge }

function graph({ t, body }: ViewProps): { nodes: Node[]; edges: Edge[] } {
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
  for (const s of body.steps) add(`step:${s.key}`, STEP, { type: "step", data: { key: s.key } })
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

const Flow = React.forwardRef<CanvasHandle, Shared>(function Flow(props, ref) {
  const flow = useReactFlow()
  React.useImperativeHandle(ref, () => ({ zoomIn: () => void flow.zoomIn(), zoomOut: () => void flow.zoomOut(), fit: () => void flow.fitView(FIT) }), [flow])
  const { nodes, edges } = React.useMemo(() => graph(props), [props.t, props.body])
  // A new step can land outside the view: bring it in, at the zoom the person chose.
  const count = React.useRef(props.body.steps.length)
  React.useEffect(() => {
    const grew = props.body.steps.length > count.current
    count.current = props.body.steps.length
    const added = grew ? nodes.find((n) => n.id === `step:${props.body.steps.at(-1)!.key}`) : undefined
    if (added) void flow.setCenter(added.position.x + STEP.width / 2, added.position.y + STEP.height / 2, { zoom: flow.getZoom() })
  }, [nodes])
  const lineOf = (source: string | null, way: string | null | undefined): Ref | null =>
    source && way ? { from: source === TRIGGER ? null : source.slice(5), way } : null
  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      fitView
      fitViewOptions={FIT}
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
    <div role="region" aria-label={props.t("drafts.wf.builder.canvasLabel")} className="h-[calc(100dvh-16rem)] min-h-[32rem] bg-muted/40 [&_[class*=attribution]_a]:text-foreground!">
      <Ctx.Provider value={props}>
        <ReactFlowProvider>
          <Flow ref={ref} {...props} />
        </ReactFlowProvider>
      </Ctx.Provider>
    </div>
  )
})

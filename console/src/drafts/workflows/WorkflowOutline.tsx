// Admin / Workflow builder / Outline (Stitch 33952fc42f3b4a5ea47d17d4e91a5cca, Outline step menu): everything the canvas
// does, by keyboard (ADR-024 D3). Nested lists of buttons rather than role="tree", which may not hold buttons.
import { Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from "@nava/ui"
import { ArrowRightIcon, CircleAlertIcon, EllipsisIcon, PencilIcon, PlusIcon, Trash2Icon, ZapIcon } from "lucide-react"

import type { DraftTranslate } from "../i18n"
import { findStep, isLocked, isSequential, outline, type LockRule, type OutlineItem, type Ref, type WorkflowBody } from "./model"
import { AddStepMenu, lineName, StepIcon, StepItems, stepName, typeName, wayName } from "./parts"

export interface ViewProps {
  t: DraftTranslate
  body: WorkflowBody
  labels: Record<string, string>
  trigger: string
  types: string[]
  /** Which lines of a read-only step offer no change. */
  rules: LockRule[]
  /** What the last check found, by step key. */
  problems: Record<string, string>
  /** The selected step, "" for the trigger, null for none. */
  selected: string | null
  onSelect(key: string | null): void
  onAdd(ref: Ref, type: string): void
}

const card = "flex min-h-14 w-full items-center gap-3 rounded-lg border bg-card px-4 py-2 text-left aria-[current=true]:bg-accent aria-[current=true]:border-primary aria-[current=true]:ring-1 aria-[current=true]:ring-primary"

export function WorkflowOutline({ t, body, labels, trigger, types, rules, problems, selected, onSelect, onAdd, onRemove }: ViewProps & { onRemove(key: string): void }) {
  const tree = outline(body)

  const addHere = (ref: Ref, text: string) => (
    <AddStepMenu
      t={t}
      body={body}
      refTo={ref}
      types={types}
      onAdd={onAdd}
      label={`${text}. ${lineName(t, body, labels, ref)}`}
      trigger={
        <Button variant="ghost" className="h-11 justify-self-start text-primary">
          <PlusIcon aria-hidden="true" />
          {text}
        </Button>
      }
    />
  )

  const item = (node: OutlineItem, i: number) => {
    if (node.kind === "empty") return <li key={`empty-${i}`}>{addHere(node.ref, t(node.ref.from === null ? "drafts.wf.add.first" : "drafts.wf.add.here"))}</li>
    if (node.kind === "continue") {
      return (
        <li key={`continue-${i}`}>
          <button type="button" className="flex min-h-11 items-center gap-2 px-2 text-sm text-primary hover:underline" onClick={() => focusStep(node.key)}>
            <ArrowRightIcon aria-hidden="true" className="size-4" />
            {t("drafts.wf.outline.continues", { step: stepName(labels, node.key) })}
          </button>
        </li>
      )
    }
    const step = findStep(body, node.key)!
    const name = stepName(labels, node.key)
    const after: Ref = { from: node.key, way: "next" }
    return (
      <li key={node.key} className="grid gap-2">
        <div className="relative">
          <button type="button" className={`${card} pr-16 ${problems[node.key] ? "border-2 border-destructive" : ""}`} data-step-key={node.key} aria-current={selected === node.key} onClick={() => onSelect(node.key)}>
            <StepIcon type={step.type} />
            <span className="flex flex-col">
              <span className="font-medium">{name}</span>
              <span className="text-xs text-muted-foreground">{typeName(t, step.type)}</span>
              <StepProblem text={problems[node.key]} />
            </span>
          </button>
          <span className="absolute top-1/2 right-2 flex -translate-y-1/2">
            <StepMenu t={t} body={body} name={name} after={isSequential(step) && !isLocked(body, after, rules) ? after : null} types={types} onAdd={onAdd} onEdit={() => onSelect(node.key)} onRemove={() => onRemove(node.key)} />
          </span>
        </div>
        {node.groups.map((group) => (
          <div key={group.ref.way} role="group" aria-label={wayName(t, body, group.ref)} className="ml-5 grid gap-2 border-l-2 pl-4">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-semibold text-muted-foreground">{wayName(t, body, group.ref)}</span>
              {isLocked(body, group.ref, rules) ? null : addHere(group.ref, t("drafts.wf.add.here"))}
            </div>
            {group.items.length > 0 ? <ul className="grid gap-2">{group.items.map(item)}</ul> : null}
          </div>
        ))}
      </li>
    )
  }

  return (
    <div role="region" aria-label={t("drafts.wf.outline.label")} className="grid content-start gap-2 p-4">
      <button type="button" className={card} data-step-key="" aria-current={selected === ""} onClick={() => onSelect("")}>
        <ZapIcon aria-hidden="true" className="size-4 shrink-0" />
        <span className="flex flex-col">
          <span className="font-medium">{trigger}</span>
          <span className="text-xs text-muted-foreground">{t("drafts.wf.trigger.starts")}</span>
        </span>
      </button>
      <ul className="grid gap-2">{tree.items.map(item)}</ul>
      {tree.loose.length > 0 ? (
        <section aria-label={t("drafts.wf.outline.loose")} className="mt-4 grid gap-2 border-t pt-3">
          <h2 className="text-sm font-semibold text-muted-foreground">{t("drafts.wf.outline.loose")}</h2>
          <ul className="grid gap-2">{tree.loose.map(item)}</ul>
        </section>
      ) : null}
    </div>
  )
}

/** The mark of a step with a problem: an icon and words, not only the red border. */
export function StepProblem({ text, clamp }: { text: string | undefined; clamp?: boolean }) {
  if (!text) return null
  return (
    <span className="flex items-start gap-1 text-xs text-destructive">
      <CircleAlertIcon aria-hidden="true" className="size-3.5 shrink-0" />
      <span className={clamp ? "line-clamp-2" : undefined}>{text}</span>
    </span>
  )
}

/** Moves focus to a step wherever the outline lists it. */
function focusStep(key: string) {
  document.querySelector<HTMLElement>(`[data-step-key="${CSS.escape(key)}"]`)?.focus()
}

function StepMenu({ t, body, name, after, types, onAdd, onEdit, onRemove }: {
  t: DraftTranslate
  body: WorkflowBody
  name: string
  /** The line "Add step after this" uses; null for a step whose ways out have their own "Add step here". */
  after: Ref | null
  types: string[]
  onAdd(ref: Ref, type: string): void
  onEdit(): void
  onRemove(): void
}) {
  const label = t("drafts.wf.outline.menu", { step: name })
  return (
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="ghost" className="size-11" />} aria-label={label}>
          <EllipsisIcon aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56" aria-label={label}>
          <DropdownMenuItem onSelect={onEdit}>
            <PencilIcon aria-hidden="true" />
            {t("drafts.wf.outline.edit")}
          </DropdownMenuItem>
          {after ? (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <PlusIcon aria-hidden="true" />
                {t("drafts.wf.outline.addAfter")}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="w-64" aria-label={t("drafts.wf.add.title")}>
                <StepItems t={t} body={body} refTo={after} types={types} onAdd={onAdd} />
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          ) : null}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={onRemove}>
            <Trash2Icon aria-hidden="true" />
            {t("drafts.wf.panel.remove")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
  )
}

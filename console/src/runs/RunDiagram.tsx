// The Diagram view of a run's steps (Stitch: Admin / Workflow run / Diagram, waiting 532ead86bc7a4f0292cf1e80c04493e2,
// failed 151307aa495844648109223735ba3cf7, stopped 728096e29c4d4fec97cf1a0b9296951b, further progress hidden
// cf1225c18f0d426eaac46970a7144682, states c9867a01c32a4ed39cab0b60d05389b3). The version is read only once this is
// shown, and only this part fails when it can't be.
import * as React from "react"
import { Button, Skeleton } from "@nava/ui"
import { CircleAlertIcon, EyeOffIcon, HistoryIcon, MinusIcon, PlusIcon, ScanIcon } from "lucide-react"

import { triggerName } from "~/admin/workflows/parts"
import { RunCanvas, type CanvasHandle } from "~/admin/workflows/WorkflowCanvas"
import type { Translate } from "~/i18n/i18n"
import type { RunClient, RunDetail, RunShape } from "./client"
import { stepMarks, takenLines } from "./diagram"
import { useShortTime } from "./parts"

const row = "flex items-center gap-3 border-b px-5 py-3 text-sm text-muted-foreground"

export function RunDiagram({ t, client, run, type, onShowList, onTryAgain }: {
  t: Translate
  client: RunClient
  run: RunDetail
  type: string
  /** Both buttons go when pressed, so the page moves the focus. */
  onShowList(): void
  onTryAgain(): void
}) {
  const { time } = useShortTime()
  const { key, version } = run.workflow
  const [shape, setShape] = React.useState<RunShape | "loading" | "error">("loading")
  const [attempt, setAttempt] = React.useState(0)
  const canvas = React.useRef<CanvasHandle>(null)
  React.useEffect(() => {
    let current = true
    setShape("loading")
    client.getShape(key, version).then(
      (next) => current && setShape(next),
      () => current && setShape("error"),
    )
    return () => void (current = false)
  }, [client, key, version, attempt])

  if (shape === "loading")
    return (
      <div role="status" className="grid min-h-[32rem] content-center justify-items-center gap-6 p-8">
        {[0, 1, 2].map((i) => (
          <Skeleton key={i} className="h-20 w-full max-w-60 motion-reduce:animate-none" />
        ))}
        <p className="text-sm text-muted-foreground">{t("runs.diagram.loading")}</p>
      </div>
    )
  if (shape === "error")
    return (
      <div role="alert" className="grid min-h-[32rem] content-center justify-items-center gap-2 p-8 text-center">
        <CircleAlertIcon aria-hidden="true" className="size-8 text-nava-danger" />
        <p className="font-semibold">{t("runs.diagram.error")}</p>
        <p className="text-sm text-muted-foreground">{t("runs.diagram.errorText")}</p>
        <div className="mt-2 flex flex-wrap justify-center gap-2">
          <Button variant="outline" className="h-11" onClick={() => (onTryAgain(), setAttempt((n) => n + 1))}>
            {t("runs.tryAgain")}
          </Button>
          <Button variant="link" className="h-11" onClick={onShowList}>
            {t("runs.diagram.showList")}
          </Button>
        </div>
      </div>
    )

  const { entity, field } = shape.body.trigger
  const dates = shape.dateLabel === undefined ? {} : { date_fields: [{ key: String(field), label: shape.dateLabel }] }
  const current = [...run.steps].reverse().find((s) => s.status !== "done") ?? run.steps[run.steps.length - 1]
  const zoom = [
    ["admin.wf.builder.zoomOut", MinusIcon, () => canvas.current?.zoomOut()],
    ["admin.wf.builder.zoomIn", PlusIcon, () => canvas.current?.zoomIn()],
    ["admin.wf.builder.fit", ScanIcon, () => canvas.current?.fit()],
  ] as const
  return (
    <>
      {run.earlier_steps_missing ? (
        <p className={row}>
          <HistoryIcon aria-hidden="true" className="size-4 shrink-0" />
          {t("runs.step.earlier")}
        </p>
      ) : null}
      {run.further_steps_hidden ? (
        <p className={row}>
          <EyeOffIcon aria-hidden="true" className="size-4 shrink-0" />
          {t("runs.diagram.hidden")}
        </p>
      ) : null}
      <div className="relative">
        <div className="absolute top-3 right-3 z-10 flex gap-2">
          {zoom.map(([name, Icon, act]) => (
            <Button key={name} variant="outline" className="size-11 bg-card" aria-label={t(name)} onClick={act}>
              <Icon aria-hidden="true" />
            </Button>
          ))}
        </div>
        <RunCanvas
          ref={canvas}
          t={t}
          label={t("runs.diagram.label")}
          body={shape.body}
          labels={shape.labels}
          trigger={triggerName(t, shape.body.trigger, [{ key: entity, label: type, fields: [], ...dates }])}
          marks={stepMarks(t, run, time)}
          taken={takenLines(shape.body, run)}
          current={current?.key ?? ""}
        />
      </div>
    </>
  )
}

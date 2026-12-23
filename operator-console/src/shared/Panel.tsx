import * as React from "react"

/** An empty, error or notice block: a heading and a sentence, with actions. `alert` announces at once. */
export function Panel({ testId, title, body, alert = false, children }: { testId: string; title: string; body: string; alert?: boolean; children?: React.ReactNode }) {
  return (
    <section data-testid={testId} role={alert ? "alert" : "status"} className="mx-auto flex max-w-md flex-col items-center gap-3 p-8 text-center">
      <h2 className="text-lg font-semibold">{title}</h2>
      <p className="text-[var(--nava-color-text-2)]">{body}</p>
      {children ? <div className="mt-2 flex flex-wrap justify-center gap-2">{children}</div> : null}
    </section>
  )
}

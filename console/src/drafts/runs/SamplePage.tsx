// A sample page for the Workflows card: every state of Stitch `Card states` (798b7642743b4d8f964f7b41402cea5d), and a
// link to a sample run for each run-page screen. The card goes into the ticket page in the second PR of TICK-1947.
import * as React from "react"
import { Link } from "@tanstack/react-router"

import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftMessageId } from "../i18n"
import type { RunClient } from "./client"
import { RunsCard } from "./RunsCard"

export interface CardSample {
  /** The catalog id of the state's name: drafts.runs.sample.{id}. */
  id: string
  client: RunClient
}

export function SamplePage({ cards, runs, runPath }: { cards: CardSample[]; runs: string[]; runPath(runId: string): string }) {
  const t = useDraftT()
  return (
    <div className="mx-auto grid w-full max-w-5xl gap-6 p-4 md:p-8">
      <div className="flex items-center gap-2">
        <h1 className="text-2xl font-semibold">{t("drafts.runs.sample.title")}</h1>
        <DraftTag />
      </div>
      {/* Above the cards: they grow as they load, and links under them would move away from a click. */}
      <nav aria-label={t("drafts.runs.sample.pages")} className="grid gap-1">
        <h2 className="font-semibold">{t("drafts.runs.sample.pages")}</h2>
        <ul className="flex flex-wrap gap-x-4">
          {runs.map((id) => (
            <li key={id}>
              <Link to={runPath(id) as never} className="inline-flex min-h-11 items-center text-sm text-primary hover:underline">
                {id}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <div className="grid items-start gap-6 sm:grid-cols-2 lg:grid-cols-3">
        {cards.map(({ id, client }) => (
          <div key={id} className="grid gap-2">
            <p className="text-sm text-muted-foreground">{t(`drafts.runs.sample.${id}` as DraftMessageId)}</p>
            <RunsCard client={client} entity="incident" id={id} runPath={runPath} />
          </div>
        ))}
      </div>
    </div>
  )
}

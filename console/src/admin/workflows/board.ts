// What the board asks of the API (ADR-024 D9). The page depends on BoardClient only; createBoardClient answers it
// through @nava/sdk. Counts and lists hold only what the reader may see: the screen adds nothing to them.
import type { NavaClient, WorkflowBoard, WorkflowBoardCardList } from "@nava/sdk"

import { patient } from "~/api/patient"

export interface BoardClient {
  /** `GET /workflow-definitions/{key}/board`. 403 for staff who are neither tenant admin nor auditor. */
  board(key: string, version: number | undefined, signal?: AbortSignal): Promise<WorkflowBoard>
  /** The same address with `runs`: `failed`, `hidden` or the id of a step, oldest first. */
  runs(key: string, runs: string, page: { version?: number | undefined; cursor?: string | undefined }, signal?: AbortSignal): Promise<WorkflowBoardCardList>
}

export function createBoardClient(api: NavaClient): BoardClient {
  return {
    board: (key, version, signal) => patient(() => api.workflows.board(key, version === undefined ? {} : { version }), signal),
    runs: (key, runs, { version, cursor }, signal) =>
      patient(() => api.workflows.boardRuns(key, runs, { ...(version === undefined ? {} : { version }), ...(cursor === undefined ? {} : { cursor }) }), signal),
  }
}

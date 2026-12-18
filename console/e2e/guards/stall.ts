import type { Page } from "@playwright/test"
import type { Har } from "./har.ts"
export const STALL_MS = 15_000
export interface StallOptions { stallMs: number; test: string; log: (line: string) => void; abandoned: string[] }
export function retryStalledLoads(_page: Page, _opts: StallOptions): void {}
export function withoutAbandoned(har: Har, _abandoned: string[]): Har { return har }

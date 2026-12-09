/** True only in `vite build --mode canary` (ADR-013 D5, TICK-1379); vite.config.ts defines it. */
declare const __NAVA_CANARY__: boolean

interface ImportMetaEnv {
  /** Set only by `--mode drafts` (.env.drafts, S57): loads src/drafts/. Unset in every release build. */
  readonly VITE_NAVA_DRAFTS?: string
}

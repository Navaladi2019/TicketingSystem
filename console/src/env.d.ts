interface ImportMetaEnv {
  /** Set only by `--mode drafts` (.env.drafts, S57): loads src/drafts/. Unset in every release build. */
  readonly VITE_NAVA_DRAFTS?: string
}

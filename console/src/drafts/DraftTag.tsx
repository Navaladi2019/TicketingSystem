import { useDraftT } from "./i18n"

/** The visible `Draft` tag next to every drafts page title. `data-nava-draft` is also what the CI bundle check searches the release build for. */
export function DraftTag() {
  const t = useDraftT()
  return (
    <span data-nava-draft="" title={t("drafts.tagHint")} className="rounded-md border px-1.5 py-0.5 text-xs font-semibold text-muted-foreground">
      {t("drafts.tag")}
    </span>
  )
}

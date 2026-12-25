import { BanIcon, CircleCheckIcon, CircleXIcon, HourglassIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"
import type { TenantState } from "~/api/operator"

const LOOK: Record<TenantState, { cls: string; Icon: typeof BanIcon }> = {
  active: { cls: "bg-[var(--nava-color-success-subtle)] text-[var(--nava-color-success)]", Icon: CircleCheckIcon },
  suspended: { cls: "bg-[var(--nava-color-danger-subtle)] text-[var(--nava-color-danger)]", Icon: BanIcon },
  provisioning: { cls: "bg-[var(--nava-color-warning-subtle)] text-[var(--nava-color-warning)]", Icon: HourglassIcon },
  abandoned: { cls: "border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] text-[var(--nava-color-text-2)]", Icon: CircleXIcon },
}

/** The state as an icon and a word, never colour alone. */
export function StateBadge({ state }: { state: TenantState }) {
  const t = useT()
  const { cls, Icon } = LOOK[state]
  return (
    <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-sm font-medium ${cls}`}>
      <Icon className="size-4" aria-hidden="true" />
      {t(`state.${state}`)}
    </span>
  )
}

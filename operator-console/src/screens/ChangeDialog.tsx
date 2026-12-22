import * as React from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, FieldError, Input } from "@nava/ui"
import { TriangleAlertIcon } from "lucide-react"

import { OperatorProblem, type TenantSummary } from "~/api/operator"
import { useApi } from "~/api/context"
import { useT, type MessageId } from "~/i18n/i18n"
import { confirmTarget, REACTIVATE_REASONS, REFERENCE_PATTERN, SUSPEND_REASONS } from "~/lib/format"

interface Props {
  tenant: TenantSummary
  etag: string
  /** The name shown in the title: the display name or "Unnamed customer". */
  label: string
  onClose: () => void
  /** Reads the tenant again; the new ETag arrives in `etag`. What was typed is kept. */
  onReload: () => Promise<void>
}

type Kind = "suspend" | "reactivate"

/**
 * Stitch "Operator / Suspend dialog" and "Operator / Reactivate dialog" (Default, Sending, Changed by someone else (412),
 * Domain doesn't match). Both send PUT .../state with the If-Match of the last read. A 412 keeps what was typed and offers
 * "Reload latest state"; any other refusal leaves the form as it is.
 */
function ChangeDialog({ kind, tenant, etag, label, onClose, onReload }: Props & { kind: Kind }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const reasons = kind === "suspend" ? SUSPEND_REASONS : REACTIVATE_REASONS
  const target = confirmTarget(tenant)
  const [reason, setReason] = React.useState("")
  const [reference, setReference] = React.useState("")
  const [confirm, setConfirm] = React.useState("")
  const [errors, setErrors] = React.useState<{ reason?: string; reference?: string; confirm?: string }>({})
  const [formError, setFormError] = React.useState<string | null>(null)
  const [conflict, setConflict] = React.useState(false)
  const [reloading, setReloading] = React.useState(false)
  const refs = { reason: React.useRef<HTMLSelectElement>(null), reference: React.useRef<HTMLInputElement>(null), confirm: React.useRef<HTMLInputElement>(null) }

  const send = useMutation({
    mutationFn: () =>
      api.setState(
        tenant.id,
        {
          state: kind === "suspend" ? "suspended" : "active",
          reason_code: reason,
          ...(reference.trim() ? { reference: reference.trim() } : {}),
          ...(kind === "suspend" ? { confirm_domain: confirm.trim() } : {}),
        },
        etag,
      ),
    onSuccess: async () => {
      await Promise.all([qc.invalidateQueries({ queryKey: ["tenant", tenant.id] }), qc.invalidateQueries({ queryKey: ["tenant-audit", tenant.id] }), qc.invalidateQueries({ queryKey: ["tenants"] })])
      onClose()
    },
    onError: (e) => {
      if (e instanceof OperatorProblem && e.status === 412) {
        setConflict(true)
        setFormError(null)
      } else if (e instanceof OperatorProblem && e.status === 409 && e.code === "tenant_provisioning") {
        setFormError(t("suspend.provisioning"))
      } else if (e instanceof OperatorProblem && e.status === 422) {
        setFormError(t(`${kind}.invalid`))
      } else {
        // A 401 or 403 is handled for the whole app (the session card, the not-allowed card); this is anything else.
        setFormError(t(`${kind}.failed`))
      }
    },
  })

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (conflict || send.isPending) return
    const next: typeof errors = {}
    if (!reason) next.reason = t("onboard.required")
    if (reference.trim() && !REFERENCE_PATTERN.test(reference.trim())) next.reference = t("suspend.referenceInvalid")
    if (kind === "suspend" && confirm.trim().toLowerCase() !== target.toLowerCase()) next.confirm = t("suspend.confirmMismatch", { target })
    setErrors(next)
    setFormError(null)
    const first = next.reason ? refs.reason : next.reference ? refs.reference : next.confirm ? refs.confirm : null
    if (first) {
      first.current?.focus()
      return
    }
    send.mutate()
  }

  const reload = async () => {
    setReloading(true)
    try {
      await onReload()
      setConflict(false)
    } catch {
      setFormError(t(`${kind}.failed`))
    } finally {
      setReloading(false)
    }
  }

  const id = (s: string) => `${kind}-${s}`
  const sending = send.isPending
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !sending) onClose() }}>
      <DialogContent aria-describedby={undefined} className="sm:max-w-[440px]" data-testid={`${kind}-dialog`}>
        <form onSubmit={submit} noValidate aria-busy={sending} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{t(`${kind}.title`, { name: label })}</DialogTitle>
            <DialogDescription className="sr-only">{t(`${kind}.title`, { name: label })}</DialogDescription>
          </DialogHeader>

          {conflict ? (
            <div role="alert" data-testid="conflict" className="flex gap-3 rounded-lg border border-[var(--nava-color-danger)]/40 bg-[var(--nava-color-danger-subtle)] p-4 text-[var(--nava-color-danger)]">
              <TriangleAlertIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />
              <div className="flex flex-col items-start gap-2">
                <p className="font-semibold">{t("conflict.title")}</p>
                <p>{t(`conflict.${kind}`)}</p>
                <Button type="button" variant="outline" disabled={reloading} onClick={() => void reload()}>
                  {reloading ? t("conflict.reloading") : t("conflict.reload")}
                </Button>
              </div>
            </div>
          ) : null}

          {kind === "suspend" ? (
            <section className="rounded-lg border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] p-4" aria-labelledby={id("effects")}>
              <h3 id={id("effects")} className="mb-2 font-semibold">{t("suspend.effects.title")}</h3>
              <ul className="list-disc pl-5">
                {([1, 2, 3, 4, 5] as const).map((n) => <li key={n}>{t(`suspend.effects.${n}`)}</li>)}
              </ul>
            </section>
          ) : (
            <div role="note" className="flex gap-3 rounded-lg border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] p-4 text-[var(--nava-color-warning)]">
              <TriangleAlertIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />
              <p><strong className="block">{t("reactivate.warning.title")}</strong> <span>{t("reactivate.warning.body")}</span></p>
            </div>
          )}

          <div className="flex flex-col gap-1">
            <label htmlFor={id("reason")} className="text-sm font-medium">{t(`${kind}.reason`)} <span aria-hidden="true" className="text-[var(--nava-color-danger)]">*</span></label>
            <select
              id={id("reason")}
              ref={refs.reason}
              value={reason}
              required
              aria-required="true"
              aria-invalid={errors.reason ? true : undefined}
              aria-describedby={errors.reason ? id("reason-error") : undefined}
              disabled={sending}
              onChange={(e) => { setReason(e.target.value); setErrors((x) => ({ ...x, reason: undefined })) }}
              className="h-10 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm"
            >
              <option value="">{t(`${kind}.reasonPlaceholder`)}</option>
              {reasons.map((r) => <option key={r} value={r}>{t(`reason.${r}` as MessageId)}</option>)}
            </select>
            {errors.reason ? <FieldError id={id("reason-error")}>{errors.reason}</FieldError> : null}
          </div>

          <div className="flex flex-col gap-1">
            <label htmlFor={id("reference")} className="text-sm font-medium">{t(`${kind}.reference`)}</label>
            <Input
              id={id("reference")}
              ref={refs.reference}
              value={reference}
              maxLength={64}
              autoComplete="off"
              spellCheck={false}
              placeholder={t(`${kind}.referencePlaceholder`)}
              disabled={sending}
              aria-invalid={errors.reference ? true : undefined}
              aria-describedby={`${id("reference-help")}${errors.reference ? ` ${id("reference-error")}` : ""}`}
              onChange={(e) => { setReference(e.target.value); setErrors((x) => ({ ...x, reference: undefined })) }}
            />
            <p id={id("reference-help")} className="text-sm text-[var(--nava-color-text-2)]">{t(`${kind}.referenceHelp`)}</p>
            {errors.reference ? <FieldError id={id("reference-error")}>{errors.reference}</FieldError> : null}
          </div>

          {kind === "suspend" ? (
            <div className="flex flex-col gap-1">
              <label htmlFor={id("confirm")} className="text-sm font-medium">{t("suspend.confirm")} <span aria-hidden="true" className="text-[var(--nava-color-danger)]">*</span></label>
              <Input
                id={id("confirm")}
                ref={refs.confirm}
                value={confirm}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder={target}
                required
                aria-required="true"
                disabled={sending}
                aria-invalid={errors.confirm ? true : undefined}
                aria-describedby={`${id("confirm-help")}${errors.confirm ? ` ${id("confirm-error")}` : ""}`}
                // No onPaste handler: pasting is allowed (RFC-038 section 5).
                onChange={(e) => { setConfirm(e.target.value); setErrors((x) => ({ ...x, confirm: undefined })) }}
              />
              <p id={id("confirm-help")} className="text-sm text-[var(--nava-color-text-2)]">{t(tenant.domains.length > 0 ? "suspend.confirmHelp" : "suspend.confirmHelpId", { target })}</p>
              {errors.confirm ? <FieldError id={id("confirm-error")}>{errors.confirm}</FieldError> : null}
            </div>
          ) : null}

          {formError ? <p role="alert" className="text-[var(--nava-color-danger)]">{formError}</p> : null}

          <DialogFooter>
            <Button type="button" variant="outline" disabled={sending} onClick={onClose}>{t(`${kind}.cancel`)}</Button>
            <Button type="submit" className={kind === "suspend" ? "bg-[var(--nava-color-danger)] text-[var(--nava-color-on-accent)] hover:bg-[var(--nava-color-danger-hover)]" : ""} disabled={conflict || sending} aria-disabled={conflict || sending}>
              {sending ? t(`${kind}.sending`) : t(`${kind}.submit`)}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export const SuspendDialog = (p: Props) => <ChangeDialog kind="suspend" {...p} />
export const ReactivateDialog = (p: Props) => <ChangeDialog kind="reactivate" {...p} />

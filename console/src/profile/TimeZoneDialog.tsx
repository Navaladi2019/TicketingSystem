import * as React from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, FieldError } from "@nava/ui"

import { useApi } from "~/api/context"
import { ME_KEY, useMe } from "~/hooks/useMe"
import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useT } from "~/i18n/i18n"
import { isValidZone } from "~/i18n/time"

const MY_TZ_KEY = ["me", "time-zone"] as const
const TENANT_DEFAULT = ""

/** The zones the browser knows, plus `current` when it is valid and not listed (for example `UTC`). */
function zoneOptions(current: string | null | undefined): string[] {
  const known: string[] = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : []
  return current && isValidZone(current) && !known.includes(current) ? [current, ...known] : known
}

/**
 * The profile's time-zone control (ADR-013-A1 A1-4): pick a zone or clear it to use the tenant's. It opens
 * from the user menu; there is no route. The PUT sends the ETag of the last read and one Idempotency-Key per
 * submit, reused on a retry; a success refreshes `Me`, which every time on screen reads.
 */
export function TimeZoneDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const me = useMe().data
  const display = useDisplayTimeZone()
  const mine = useQuery({ queryKey: MY_TZ_KEY, queryFn: () => api.me.getTimeZone(), enabled: open, staleTime: 0, gcTime: 0 })
  const saved = mine.data ? mine.data.time_zone : (me?.time_zone ?? null)
  const [choice, setChoice] = React.useState<string>(TENANT_DEFAULT)
  const [fieldError, setFieldError] = React.useState<string | null>(null)
  const [formError, setFormError] = React.useState<string | null>(null)
  const key = React.useRef<string | null>(null)

  // Start from the saved zone each time the dialog opens or the read lands.
  React.useEffect(() => {
    if (open) setChoice(saved ?? TENANT_DEFAULT)
  }, [open, saved])

  // Each opening is a new submission: no old error and no old Idempotency-Key (a reused key could answer 409).
  React.useEffect(() => {
    if (open) {
      setFieldError(null)
      setFormError(null)
      key.current = null
    }
  }, [open])

  const save = useMutation({
    mutationFn: (zone: string | null) => {
      key.current ??= globalThis.crypto.randomUUID()
      return api.me.setTimeZone(zone, { etag: mine.data?.etag ?? "", idempotencyKey: key.current })
    },
    onSuccess: async () => {
      key.current = null
      await qc.invalidateQueries({ queryKey: ME_KEY })
      onOpenChange(false)
    },
    onError: (err) => {
      // A definite answer ends this submit; a network or 5xx failure keeps the key, so a retry is the same request.
      if (err instanceof NavaProblem && err.status < 500) key.current = null
      if (err instanceof NavaProblem && err.status === 422) setFieldError(t("profile.timeZone.invalid"))
      else if (err instanceof NavaProblem && err.status === 412) {
        setFormError(t("profile.timeZone.conflict"))
        void mine.refetch()
      } else setFormError(t("profile.timeZone.failed"))
    },
  })

  const options = zoneOptions(saved)
  const tenantZone = me?.tenant_time_zone ?? ""
  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    setFieldError(null)
    setFormError(null)
    save.mutate(choice === TENANT_DEFAULT ? null : choice)
  }
  const errorId = "profile-time-zone-error"

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{t("profile.timeZone.title")}</DialogTitle>
            <DialogDescription>{t("profile.timeZone.description", { zone: display.zone })}</DialogDescription>
          </DialogHeader>
          {display.rejected ? (
            <p role="status" data-testid="time-zone-rejected" className="text-sm">
              {t("profile.timeZone.rejected", { zone: display.rejected })}
            </p>
          ) : null}
          <div className="flex flex-col gap-2">
            <label htmlFor="profile-time-zone" className="text-sm font-medium">
              {t("profile.timeZone.label")}
            </label>
            <select
              id="profile-time-zone"
              value={choice}
              onChange={(e) => {
                setChoice(e.target.value)
                key.current = null // another body is another request: it gets its own Idempotency-Key
                setFieldError(null)
              }}
              disabled={mine.isPending}
              aria-invalid={fieldError ? true : undefined}
              aria-describedby={fieldError ? errorId : undefined}
              className="h-9 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm"
            >
              <option value={TENANT_DEFAULT}>{t("profile.timeZone.useTenant", { zone: tenantZone })}</option>
              {options.map((z) => (
                <option key={z} value={z}>
                  {z}
                </option>
              ))}
            </select>
            {fieldError ? <FieldError id={errorId}>{fieldError}</FieldError> : null}
          </div>
          {formError ? <FieldError>{formError}</FieldError> : null}
          {mine.isError ? (
            <p role="alert" data-testid="time-zone-load-failed" className="text-sm text-destructive">
              {t("profile.timeZone.loadFailed")}
            </p>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("profile.timeZone.cancel")}
            </Button>
            <Button type="submit" disabled={mine.isPending || mine.isError || save.isPending}>
              {t("profile.timeZone.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

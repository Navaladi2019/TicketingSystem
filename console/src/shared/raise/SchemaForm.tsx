// The console's raise form: the shared form (@nava/ui/forms, TICK-1538) with the console's catalog, time zone and
// state panel. Re-exports the rest, so imports stay as they are.
import { SchemaForm as SharedForm, type SchemaFormProps as SharedProps } from "@nava/ui/forms"
import { FileQuestionIcon } from "lucide-react"

import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useT } from "~/i18n/i18n"
import { StatePanel } from "~/states/states"

export * from "../../../../ui/src/forms/SchemaForm"

export type SchemaFormProps = Omit<SharedProps, "t" | "zone" | "renderNoFields">

export function SchemaForm(props: SchemaFormProps) {
  const t = useT()
  const { zone } = useDisplayTimeZone()
  return <SharedForm {...props} t={t} zone={zone} renderNoFields={(noun) => <StatePanel testId="raise-no-fields" icon={<FileQuestionIcon className="size-10" />} title={t(`${noun}.raise.noFields.title`)} body={t(`${noun}.raise.noFields.body`)} alert />} />
}

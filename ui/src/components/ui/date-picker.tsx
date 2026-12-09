// The shadcn "date picker" recipe (Popover + Calendar), single date, as an ISO yyyy-mm-dd string.
import * as React from "react"
import { cn } from "cn"
import { CalendarIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Calendar } from "@/components/ui/calendar"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"

function DatePicker({
  value,
  onValueChange,
  placeholder,
  label,
  className,
}: {
  value: string | null
  onValueChange: (value: string | null) => void
  /** Shown while no date is chosen. */
  placeholder: string
  /** Accessible name of the calendar. */
  label: string
  className?: string
}) {
  const [open, setOpen] = React.useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger render={<Button variant="outline" className={cn("justify-start font-normal", className)} />}>
        <CalendarIcon aria-hidden="true" />
        {value ?? placeholder}
      </PopoverTrigger>
      <PopoverContent className="w-auto p-0" aria-label={label}>
        <Calendar
          mode="single"
          aria-label={label}
          value={value}
          onValueChange={(next) => {
            onValueChange(typeof next === "string" ? next : null)
            setOpen(false)
          }}
        />
      </PopoverContent>
    </Popover>
  )
}

export { DatePicker }

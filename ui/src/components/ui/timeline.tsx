// Hand-written on @ui-sdk/react: the shadcn ui-sdk-nova registry has no timeline item.
import * as React from "react"
import * as TimelinePrimitive from "@ui-sdk/react/timeline"
import { cn } from "cn"

function Timeline({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.Timeline>) {
  return <TimelinePrimitive.Timeline data-slot="timeline" className={cn("flex flex-col text-sm", className)} {...props} />
}

function TimelineItem({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.TimelineItem>) {
  return (
    <TimelinePrimitive.TimelineItem
      className={cn("relative flex flex-col gap-0.5 rounded-md pb-4 pl-6 outline-none focus-visible:ring-3 focus-visible:ring-ring/50", className)}
      {...props}
    />
  )
}

function TimelineMarker({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.TimelineMarker>) {
  return <TimelinePrimitive.TimelineMarker className={cn("absolute top-1.5 left-1 size-2 rounded-full bg-primary", className)} {...props} />
}

function TimelineTitle({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.TimelineTitle>) {
  return <TimelinePrimitive.TimelineTitle className={cn("font-medium", className)} {...props} />
}

function TimelineDescription({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.TimelineDescription>) {
  return <TimelinePrimitive.TimelineDescription className={cn("text-muted-foreground", className)} {...props} />
}

function TimelineTime({ className, ...props }: React.ComponentProps<typeof TimelinePrimitive.TimelineTime>) {
  return <TimelinePrimitive.TimelineTime className={cn("text-xs text-muted-foreground", className)} {...props} />
}

export { Timeline, TimelineItem, TimelineMarker, TimelineTitle, TimelineDescription, TimelineTime }

// Every string the vendored components show comes from here, never from a literal in a component
// (ADR-013 D6). The console feeds it from its ICU catalog; a host with no provider gets an error,
// not silent English.
import * as React from "react"

export interface UiLabels {
  close: string
  closeToast: string
  removeChip: string
  resizeDrawer: string
  pagination: string
  previousPage: string
  nextPage: string
  previous: string
  next: string
  morePages: string
  sidebar: string
  sidebarDescription: string
  toggleSidebar: string
}

const LabelsContext = React.createContext<UiLabels | null>(null)

export function UiLabelsProvider({ labels, children }: { labels: UiLabels; children: React.ReactNode }) {
  return <LabelsContext.Provider value={labels}>{children}</LabelsContext.Provider>
}

export function useUiLabels(): UiLabels {
  const labels = React.useContext(LabelsContext)
  if (!labels) throw new Error("useUiLabels: wrap the app in <UiLabelsProvider> (labels come from the console catalog)")
  return labels
}

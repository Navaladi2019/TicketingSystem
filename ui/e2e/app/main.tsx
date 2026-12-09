// One page with every contract C1 component, built by `vite build` and served under the ADR-013 D4 CSP.
import * as React from "react"
import { createRoot } from "react-dom/client"
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query"
import { createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"

import * as UI from "../../src"
import "../../src/styles.css"

type Row = { id: string; title: string; state: string }
const rows: Row[] = [
  { id: "INC-1", title: "Printer offline", state: "New" },
  { id: "INC-2", title: "VPN drops", state: "In progress" },
]

const columns: UI.ColumnDef<Row, unknown>[] = [
  {
    id: "select",
    enableSorting: false,
    header: "Select",
    cell: ({ row }) => (
      <UI.Checkbox aria-label={`Select ${row.original.id}`} checked={row.getIsSelected()} onCheckedChange={(v) => row.toggleSelected(v === true)} />
    ),
  },
  { accessorKey: "title", header: "Title" },
  { accessorKey: "state", header: "State", enableSorting: false },
  {
    id: "actions",
    enableSorting: false,
    header: "Actions",
    cell: ({ row }) => (
      <UI.DropdownMenu>
        <UI.DropdownMenuTrigger render={<UI.Button variant="ghost" size="sm" />}>Actions for {row.original.id}</UI.DropdownMenuTrigger>
        <UI.DropdownMenuContent>
          <UI.DropdownMenuItem>Open</UI.DropdownMenuItem>
          <UI.DropdownMenuItem>Assign to me</UI.DropdownMenuItem>
        </UI.DropdownMenuContent>
      </UI.DropdownMenu>
    ),
  },
]

const toaster = UI.createToaster()
const fruits = ["Apple", "Banana", "Cherry"]

function Gallery() {
  const { data = [] } = useQuery({ queryKey: ["rows"], queryFn: () => rows })
  const [sorting, setSorting] = React.useState<UI.SortingState>([])
  const [selection, setSelection] = React.useState<UI.RowSelectionState>({})
  const [date, setDate] = React.useState<string | null>("2026-12-09")

  return (
    <UI.SidebarProvider>
      <UI.Sidebar>
        <UI.SidebarContent>
          <UI.SidebarGroup>
            <UI.SidebarGroupLabel>Navigation</UI.SidebarGroupLabel>
            <UI.SidebarMenu>
              <UI.SidebarMenuItem>
                <UI.SidebarMenuButton isActive>Queue</UI.SidebarMenuButton>
              </UI.SidebarMenuItem>
            </UI.SidebarMenu>
          </UI.SidebarGroup>
        </UI.SidebarContent>
      </UI.Sidebar>
      <UI.SidebarInset>
        <div className="flex flex-col items-start gap-4 p-4">
          <UI.SidebarTrigger />
          <h1>Gallery</h1>
          <UI.Button>Primary</UI.Button>
          <UI.Field>
            <UI.FieldLabel htmlFor="title">Title</UI.FieldLabel>
            <UI.Input id="title" />
            <UI.FieldDescription>A short summary.</UI.FieldDescription>
          </UI.Field>

          <UI.Select defaultValue="low">
            <UI.SelectTrigger aria-label="Priority">
              <UI.SelectValue />
            </UI.SelectTrigger>
            <UI.SelectContent>
              <UI.SelectItem value="low">Low</UI.SelectItem>
              <UI.SelectItem value="high">High</UI.SelectItem>
            </UI.SelectContent>
          </UI.Select>

          <UI.Combobox>
            <UI.ComboboxInput aria-label="Fruit" />
            <UI.ComboboxContent>
              <UI.ComboboxList aria-label="Fruits">
                {fruits.map((fruit) => (
                  <UI.ComboboxItem key={fruit} value={fruit}>
                    {fruit}
                  </UI.ComboboxItem>
                ))}
              </UI.ComboboxList>
            </UI.ComboboxContent>
          </UI.Combobox>

          <UI.DatePicker value={date} onValueChange={setDate} placeholder="Pick a date" label="Due date" />

          <UI.Dialog>
            <UI.DialogTrigger render={<UI.Button variant="outline" />}>Open dialog</UI.DialogTrigger>
            <UI.DialogContent>
              <UI.DialogHeader>
                <UI.DialogTitle>Dialog title</UI.DialogTitle>
                <UI.DialogDescription>Dialog body.</UI.DialogDescription>
              </UI.DialogHeader>
            </UI.DialogContent>
          </UI.Dialog>

          <UI.Drawer>
            <UI.DrawerTrigger render={<UI.Button variant="outline" />}>Open drawer</UI.DrawerTrigger>
            <UI.DrawerContent>
              <UI.DrawerHeader>
                <UI.DrawerTitle>Drawer title</UI.DrawerTitle>
                <UI.DrawerDescription>Drawer body.</UI.DrawerDescription>
              </UI.DrawerHeader>
              <UI.DrawerFooter>
                <UI.DrawerClose render={<UI.Button />}>Done</UI.DrawerClose>
              </UI.DrawerFooter>
            </UI.DrawerContent>
          </UI.Drawer>

          <UI.DropdownMenu>
            <UI.DropdownMenuTrigger render={<UI.Button variant="outline" />}>Open menu</UI.DropdownMenuTrigger>
            <UI.DropdownMenuContent>
              <UI.DropdownMenuItem>First</UI.DropdownMenuItem>
              <UI.DropdownMenuItem>Second</UI.DropdownMenuItem>
            </UI.DropdownMenuContent>
          </UI.DropdownMenu>

          <UI.Tabs defaultValue="a">
            <UI.TabsList aria-label="Sections">
              <UI.TabsTrigger value="a">Details</UI.TabsTrigger>
              <UI.TabsTrigger value="b">History</UI.TabsTrigger>
            </UI.TabsList>
            <UI.TabsContent value="a">Details panel</UI.TabsContent>
            <UI.TabsContent value="b">History panel</UI.TabsContent>
          </UI.Tabs>

          <UI.Toaster toaster={toaster}>
            <UI.Button variant="outline" onClick={() => toaster.success({ title: "Saved", description: "Your change was saved." })}>
              Show toast
            </UI.Button>
          </UI.Toaster>

          <UI.Tooltip>
            <UI.TooltipTrigger render={<UI.Button variant="outline" />}>Hover me</UI.TooltipTrigger>
            <UI.TooltipContent>Tooltip text</UI.TooltipContent>
          </UI.Tooltip>

          <UI.Pagination>
            <UI.PaginationContent>
              <UI.PaginationItem>
                <UI.PaginationLink href="#page-1" isActive>
                  1
                </UI.PaginationLink>
              </UI.PaginationItem>
              <UI.PaginationItem>
                <UI.PaginationLink href="#page-2">2</UI.PaginationLink>
              </UI.PaginationItem>
            </UI.PaginationContent>
          </UI.Pagination>

          <UI.Timeline aria-label="History">
            <UI.TimelineItem>
              <UI.TimelineMarker />
              <UI.TimelineTitle>Created</UI.TimelineTitle>
              <UI.TimelineTime dateTime="2026-12-09">9 Dec 2026</UI.TimelineTime>
              <UI.TimelineDescription>Raised by You.</UI.TimelineDescription>
            </UI.TimelineItem>
          </UI.Timeline>

          <UI.DataTable
            caption="Incidents"
            columns={columns}
            data={data}
            getRowId={(row) => row.id}
            sorting={sorting}
            onSortingChange={setSorting}
            rowSelection={selection}
            onRowSelectionChange={setSelection}
            cursor="next"
            onNextPage={() => {}}
            total={{ text: "2" }}
            labels={{ previous: "Previous page", next: "Next page", empty: "No records", total: (n) => `${n} records` }}
          />
        </div>
      </UI.SidebarInset>
    </UI.SidebarProvider>
  )
}

const LABELS: UI.UiLabels = {
  close: "Close", closeToast: "Close toast", removeChip: "Remove", resizeDrawer: "Resize", pagination: "pagination",
  previousPage: "Go to previous page", nextPage: "Go to next page", previous: "Previous", next: "Next", morePages: "More pages",
  sidebar: "Sidebar", sidebarDescription: "Displays the mobile sidebar.", toggleSidebar: "Toggle Sidebar",
}

const router = createRouter({ routeTree: createRootRoute({ component: Gallery, notFoundComponent: Gallery }) })

createRoot(document.getElementById("root")!).render(
  <UI.UiLabelsProvider labels={LABELS}>
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </UI.UiLabelsProvider>
)

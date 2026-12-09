// PLAN-014 contract C1: the TanStack data-table recipe over the vendored Table, with server-side
// sorting and cursor paging. It holds no rows of its own and only renders the columns it is given.
import * as React from "react"
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
  type ColumnDef,
  type OnChangeFn,
  type RowSelectionState,
  type SortingState,
} from "@tanstack/react-table"
import { ArrowDownIcon, ArrowUpIcon, ChevronsUpDownIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export interface DataTableLabels {
  previous: string
  next: string
  empty: string
  total: (total: string) => string
}

export interface DataTableProps<Row> {
  /** Accessible name of the table. */
  caption: string
  columns: ColumnDef<Row, unknown>[]
  data: Row[]
  getRowId: (row: Row) => string
  labels: DataTableLabels
  sorting?: SortingState
  onSortingChange?: OnChangeFn<SortingState>
  rowSelection?: RowSelectionState
  onRowSelectionChange?: OnChangeFn<RowSelectionState>
  /** The next page's cursor as the server returned it; null or undefined on the last page. */
  cursor?: string | null | undefined
  onNextPage?: (cursor: string) => void
  /** Leave out on the first page. */
  onPrevPage?: (() => void) | undefined
  /** The result of the SDK's describeTotal. */
  total?: { text: string } | undefined
}

export function DataTable<Row>({
  caption,
  columns,
  data,
  getRowId,
  labels,
  sorting = [],
  onSortingChange,
  rowSelection = {},
  onRowSelectionChange,
  cursor,
  onNextPage,
  onPrevPage,
  total,
}: DataTableProps<Row>) {
  const table = useReactTable({
    data,
    columns,
    getRowId,
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    manualSorting: true,
    enableSorting: onSortingChange !== undefined,
    state: { sorting, rowSelection },
    ...(onSortingChange ? { onSortingChange } : {}),
    ...(onRowSelectionChange ? { onRowSelectionChange } : {}),
  })

  return (
    <div className="flex flex-col gap-2">
      <Table aria-label={caption}>
        <TableHeader>
          {table.getHeaderGroups().map((group) => (
            <TableRow key={group.id}>
              {group.headers.map((header) => {
                const sorted = header.column.getIsSorted()
                const content = header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())
                return (
                  <TableHead
                    key={header.id}
                    aria-sort={sorted === "asc" ? "ascending" : sorted === "desc" ? "descending" : undefined}
                  >
                    {header.column.getCanSort() ? (
                      <Button variant="ghost" size="sm" onClick={header.column.getToggleSortingHandler()}>
                        {content}
                        {sorted === "asc" ? (
                          <ArrowUpIcon aria-hidden="true" />
                        ) : sorted === "desc" ? (
                          <ArrowDownIcon aria-hidden="true" />
                        ) : (
                          <ChevronsUpDownIcon aria-hidden="true" />
                        )}
                      </Button>
                    ) : (
                      content
                    )}
                  </TableHead>
                )
              })}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody>
          {table.getRowModel().rows.length === 0 ? (
            <TableRow>
              <TableCell colSpan={columns.length} className="text-center text-muted-foreground">
                {labels.empty}
              </TableCell>
            </TableRow>
          ) : (
            table.getRowModel().rows.map((row) => (
              <TableRow key={row.id} data-state={row.getIsSelected() ? "selected" : undefined}>
                {row.getVisibleCells().map((cell) => (
                  <TableCell key={cell.id}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</TableCell>
                ))}
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
      <div className="flex items-center justify-end gap-2 text-sm">
        {total ? (
          <span role="status" className="mr-auto text-muted-foreground">
            {labels.total(total.text)}
          </span>
        ) : null}
        <Button variant="outline" size="sm" disabled={!onPrevPage} onClick={onPrevPage}>
          {labels.previous}
        </Button>
        <Button variant="outline" size="sm" disabled={!cursor || !onNextPage} onClick={() => cursor && onNextPage?.(cursor)}>
          {labels.next}
        </Button>
      </div>
    </div>
  )
}

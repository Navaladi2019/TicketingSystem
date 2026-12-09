import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { fakeApi, renderState } from "./harness"

function Names({ ids }: { ids: string[] }) {
  const { nameOf } = usePrincipalNames(ids, "t1")
  return (
    <ul>
      {ids.slice(0, 3).map((id, i) => (
        <li key={id} data-testid={`n${i}`}>
          {nameOf(id)}
        </li>
      ))}
    </ul>
  )
}

const id = (n: number) => `00000000-0000-0000-0000-${String(n).padStart(12, "0")}`

describe("usePrincipalNames", () => {
  it("batches at most 100 ids per call and sends each id once", async () => {
    const ids = [...Array.from({ length: 250 }, (_, i) => id(i)), id(0), id(1)]
    const { api, calls } = fakeApi({ principals: [{ id: id(0), kind: "user", display_name: "Ada" }] })
    await renderState(api, <Names ids={ids} />)
    await expect.element(page.getByTestId("n0")).toHaveTextContent("Ada")
    expect(calls.principals.map((c) => c.length).sort((a, b) => a - b)).toEqual([50, 100, 100])
    expect(new Set(calls.principals.flat()).size).toBe(250)
  })

  it("shows User + short id for a null name and for an id that did not resolve", async () => {
    const { api } = fakeApi({ principals: [{ id: id(1), kind: "user", display_name: null }] })
    await renderState(api, <Names ids={[id(1), id(2)]} />)
    await expect.element(page.getByTestId("n0")).toHaveTextContent("User 00000000")
    await expect.element(page.getByTestId("n1")).toHaveTextContent("User 00000000")
  })

  it("renders a name with markup as text", async () => {
    const name = '<img src=x onerror="window.__p=1">'
    const { api } = fakeApi({ principals: [{ id: id(3), kind: "user", display_name: name }] })
    await renderState(api, <Names ids={[id(3)]} />)
    await expect.element(page.getByTestId("n0")).toHaveTextContent(name)
    expect(document.querySelector('[data-testid="n0"] img')).toBeNull()
  })
})

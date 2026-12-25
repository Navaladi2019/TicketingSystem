<!-- TICK-1563 comment 01a2acf8-ff02-7ac3-be4b-bb42458091ad, 2026-12-25T11:32:09Z -->

### SP-1 report: React Flow or the Workflow Builder SDK

**Verdict: A, React Flow, PASSES. B, the Workflow Builder SDK, FAILS (CSP, and its peer pin).**
- **Hypothesis:** `@xyflow/react` renders a 200-step workflow under the console's CSP (`script-src 'self'; style-src 'self'; font-src 'self'`) with React 19.3.1, and the SDK does too.
- **Pass/fail:** zero `securitypolicyviolation` events and console errors, and all 200 nodes in the DOM.
- **Setup:** Windows 11, Node 22.12.0, Vite 8.4.2, Chromium from Playwright 1.65.2. The page is a production build served with the CSP from `internal/consolebundle/consolebundle.go:69`. The graph has 200 steps and 249 edges; every 4th step is a choice that rejoins two steps later.

| | React Flow `@xyflow/react` **13.1.0** (MIT) | Workflow Builder SDK `@workflowbuilder/sdk` **4.0.0** (Apache-2.0, LICENSE file read) |
|---|---|---|
| Install with React 19.3.1 | Clean | **ERESOLVE** with `@xyflow/react` 13: it requires `^12`. Installed only with 12.12.1 |
| CSP violations | **0**. No `<style>` tags injected | **48 (26 unique).** `style-src-elem` blocked inline styles from `index-*.js:47` (`goober`, through `notistack`). `font-src` blocked `data:` fonts |
| Nodes / edges in the DOM | 200 / 249 | 200 / 249 |
| JS, gzip | 154 kB for React + React Flow; 171 kB with dagre | 425 kB, plus a 172 kB lazy syntax-highlighter chunk; CSS 52 kB, plus bundled fonts |
| Format | Our nodes and edges, mapped from `nava.workflow/v1` | Its own `DiagramModel` (`ReactFlowJsonObject`, positions inside), to translate both ways. Saves to `localStorage` by default. Its own docs call its layout "a quick approximation, not production auto-layout" |
| Timings (unscored) | dagre 360 ms, elk 1,133 ms, first render 1,666 ms | first render 394 ms |

- **Timings:** they are **not budget-grade.** The host was running about 10 other agent tasks. I propose no budget from them; the D2 render budget stays **unverified**.
- **Not checked:** the React Flow attribution, so R2 stands as written. Keyboard access beyond one Tab, which is D3's job.
- **Implication:** close option B. Pin `@xyflow/react` 13.1.0. The RFC's 2026-12-14 sources predate v13, so cite 13.x.


<details><summary>SP-1 code (throwaway)</summary>

```js
// graph.js
export function makeGraph(n = 200) {
  const nodes = [], edges = [];
  for (let i = 0; i < n; i++) nodes.push({ id: 's' + i, label: (i % 4 === 0 ? 'condition ' : 'step ') + i });
  for (let i = 0; i < n - 1; i++) {
    edges.push({ id: `e${i}-${i + 1}`, source: 's' + i, target: 's' + (i + 1) });
    if (i % 4 === 0 && i + 3 < n) edges.push({ id: `e${i}-${i + 3}`, source: 's' + i, target: 's' + (i + 3) });
  }
  return { nodes, edges };
}
// rf/main.jsx: dagre layout (rankdir TB, 180x40 nodes) timed; elk.bundled 'layered' timed;
// <ReactFlow nodes edges fitView onInit={…}><Background/><Controls/></ReactFlow>
// wb/main.jsx: <WorkflowBuilder.Root name="sp1" initialNodes initialEdges
//   integration={{ strategy: 'props', onSave: async () => ({}) }} onLoad={…}/>
// csp-serve-check.mjs: node http server over dist/ with the console CSP header, then
// Playwright chromium: collect console errors, pageerror and securitypolicyviolation
// events for 4 s, count .react-flow__node, .react-flow__edge and <style> tags.
```
**Rerun:** in each app, `npm i --save-exact react@19.3.1 react-dom@19.3.1 vite@8.4.2 @vitejs/plugin-react`, plus `@xyflow/react@13.1.0 @dagrejs/dagre@3.1.5 elkjs@0.12.2` for A or `@workflowbuilder/sdk@4.0.0 @xyflow/react@12 zustand` for B. Then `npx vite build && node csp-serve-check.mjs dist 5199`.
</details>


### Proposed pin-list entries (for the engineer who owns the console's `package.json`)

| Package | Pin | Reason |
|---|---|---|
| `@xyflow/react` | `13.1.0` | SP-1 (2026-12-25): no CSP violations with React 19.3.1; MIT |
| `@dagrejs/dagre` | `3.1.5` | SP-1: MIT, +16 kB gzip |
| `@workflowbuilder/sdk` | **do not use** (4.0.0) | Breaks `style-src 'self'` and `font-src 'self'`; needs `@xyflow/react ^12` |
| `elkjs` | **do not use** (0.12.2) | EPL-2.0; +454 kB gzip |

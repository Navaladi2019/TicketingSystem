// CI-C10 negative tests (TICK-1378): the air-gap guard turns red on each thing it bans.
import assert from "node:assert/strict"
import { mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"

import { scan } from "../scripts/airgap.mjs"

function bundle(files) {
  const dir = mkdtempSync(join(tmpdir(), "airgap-"))
  for (const [name, text] of Object.entries(files)) writeFileSync(join(dir, name), text)
  return dir
}

for (const [name, file, text] of [
  ["a CDN url() in CSS", "a.css", ".x{background:url(https://cdn.example.com/a.png)}"],
  ["a quoted CDN font url()", "a.css", "@font-face{src:url('https://fonts.example.com/inter.woff2')}"],
  ["a protocol-relative url()", "a.css", ".x{background:url(//cdn.example.com/a.png)}"],
  ["a CSS @import from a CDN", "a.css", '@import "https://cdn.example.com/x.css";'],
  ["a CSS @import url() from a CDN", "a.css", "@import url(https://cdn.example.com/x.css);"],
  ["a dynamic import() from a CDN", "a.js", 'const m=await import("https://cdn.example.com/m.js")'],
  ["a script src from a CDN", "index.html", '<script src="https://cdn.example.com/x.js"></script>'],
  ["a src property set in code", "a.js", 'img.src="http://tracker.example.com/p.gif"'],
  ["eval()", "a.js", "const f=eval(code)"],
  ["new Function()", "a.js", 'const f=new Function("return 1")'],
]) {
  test(`air-gap fails on ${name}`, () => {
    const dir = bundle({ [file]: text })
    try {
      assert.equal(scan([dir]).length, 1, text)
    } finally {
      rmSync(dir, { recursive: true })
    }
  })
}

test("air-gap allows the configured issuer, same-origin loads and plain strings", () => {
  const dir = bundle({
    "a.css": ".x{background:url(/assets/a.png)} .y{background:url(data:image/png;base64,AAAA)}",
    "a.js": 'const ns="http://www.w3.org/2000/svg"; const m=await import("./chunk.js"); x.evaluate(); retrieval(1); img.src="/assets/a.png"',
    "index.html": '<script type="module" src="/assets/index-abc.js"></script><link href="http://kc.example/realms/nava">',
    "b.js": 'fetch(issuer); a.src="http://kc.example:8081/realms/nava/x"',
  })
  try {
    assert.deepEqual(scan([dir], ["http://kc.example:8081"]), [])
  } finally {
    rmSync(dir, { recursive: true })
  }
})

test("an allowed origin is not a prefix match on the host", () => {
  const dir = bundle({ "a.js": 'a.src="http://kc.example.evil.com/x"' })
  try {
    assert.equal(scan([dir], ["http://kc.example"]).length, 1)
  } finally {
    rmSync(dir, { recursive: true })
  }
})

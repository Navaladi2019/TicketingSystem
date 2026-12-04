import { test } from "node:test";
import assert from "node:assert/strict";
import { checkSource } from "../scripts/lint-no-eval.ts";

const bad: Array<[string, string]> = [
  ["eval", `eval("1")`],
  ["globalThis.eval", `globalThis.eval("1")`],
  ["new Function", `new Function("return 1")`],
  ["Function()", `Function("return 1")()`],
  ["window.Function", `new window.Function("a")`],
  ["setTimeout string", `setTimeout("go()", 1)`],
  ["innerHTML dynamic", `el.innerHTML = "<b>" + x`],
  ["innerHTML template", "el.innerHTML = `<b>${x}</b>`"],
  ["outerHTML dynamic", `el.outerHTML = x`],
  ["insertAdjacentHTML dynamic", `el.insertAdjacentHTML("beforeend", x)`],
  ["innerHTML +=", `e.innerHTML += x`],
  ["outerHTML +=", `e.outerHTML += "<b>"`],
  ["comma-wrapped eval", `(0, eval)(x)`],
  ["parenthesised eval", `(eval)(x)`],
  ["globalThis string-index eval", `globalThis["eval"](x)`],
  ["window string-index Function", `new window["Function"](x)`],
  ["document.write dynamic", `document.write(x)`],
];
for (const [name, src] of bad) test(`lint rejects ${name}`, () => assert.equal(checkSource(src).length, 1, src));

const good: Array<[string, string]> = [
  ["textContent", `el.textContent = x`],
  ["innerHTML literal clear", `el.innerHTML = ""`],
  ["function-valued timer", `setTimeout(() => go(), 1)`],
  ["a method named eval on an object", `obj.eval(1)`],
  ["identifier named reeval", `reeval(1)`],
];
for (const [name, src] of good) test(`lint allows ${name}`, () => assert.deepEqual(checkSource(src), [], src));

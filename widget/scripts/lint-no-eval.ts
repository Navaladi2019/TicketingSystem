// ADR-007 D8 lint rule: the widget must run under a CSP without `unsafe-eval`/`unsafe-inline`.
// Bans eval, new Function, string timers, and innerHTML-style sinks fed anything but a string literal.
// Uses the TypeScript parser already in devDependencies: no new dependency.
import ts from "typescript";
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export interface Finding { file: string; line: number; message: string }

const HTML_SINKS = new Set(["innerHTML", "outerHTML"]);
const HTML_CALLS = new Set(["insertAdjacentHTML", "write", "writeln"]);
const TIMERS = new Set(["setTimeout", "setInterval"]);

/** The name a call or `new` targets: `eval`, `(0, eval)`, `globalThis.eval`, `globalThis["eval"]`, `window.Function` all count. */
function calleeName(e: ts.Expression): string | undefined {
  if (ts.isParenthesizedExpression(e)) return calleeName(e.expression);
  if (ts.isBinaryExpression(e) && e.operatorToken.kind === ts.SyntaxKind.CommaToken) return calleeName(e.right);
  if (ts.isIdentifier(e)) return e.text;
  if (ts.isPropertyAccessExpression(e) && ts.isIdentifier(e.expression) && ["globalThis", "window", "self"].includes(e.expression.text)) return e.name.text;
  if (ts.isElementAccessExpression(e) && ts.isIdentifier(e.expression) && ["globalThis", "window", "self"].includes(e.expression.text) && ts.isStringLiteralLike(e.argumentExpression)) return e.argumentExpression.text;
  return undefined;
}
const isLiteral = (e: ts.Expression | undefined) => !!e && (ts.isStringLiteral(e) || ts.isNoSubstitutionTemplateLiteral(e));

export function checkSource(text: string, file = "input.ts"): Finding[] {
  const sf = ts.createSourceFile(file, text, ts.ScriptTarget.ES2022, true);
  const out: Finding[] = [];
  const report = (n: ts.Node, message: string) => out.push({ file, line: sf.getLineAndCharacterOfPosition(n.getStart(sf)).line + 1, message });
  const visit = (n: ts.Node): void => {
    if (ts.isCallExpression(n) || ts.isNewExpression(n)) {
      const name = calleeName(n.expression);
      const args = n.arguments ?? [];
      if (name === "eval") report(n, "eval is banned (ADR-007 D8)");
      else if (name === "Function") report(n, "Function constructor is banned (ADR-007 D8)");
      else if (name && TIMERS.has(name) && args[0] && !ts.isArrowFunction(args[0]) && !ts.isFunctionExpression(args[0]) && !ts.isIdentifier(args[0]) && !ts.isPropertyAccessExpression(args[0])) report(n, `${name} with a string is banned`);
      if (ts.isCallExpression(n) && ts.isPropertyAccessExpression(n.expression)) {
        const m = n.expression.name.text;
        const target = m === "insertAdjacentHTML" ? args[1] : args[0];
        if (HTML_CALLS.has(m) && (m === "insertAdjacentHTML" || (ts.isIdentifier(n.expression.expression) && n.expression.expression.text === "document")) && !isLiteral(target)) report(n, `${m} with a dynamic string is banned`);
      }
    }
    if (ts.isBinaryExpression(n) && (n.operatorToken.kind === ts.SyntaxKind.EqualsToken || n.operatorToken.kind === ts.SyntaxKind.PlusEqualsToken)) {
      const l = n.left;
      const prop = ts.isPropertyAccessExpression(l) ? l.name.text : ts.isElementAccessExpression(l) && ts.isStringLiteral(l.argumentExpression) ? l.argumentExpression.text : undefined;
      if (prop && HTML_SINKS.has(prop) && (n.operatorToken.kind === ts.SyntaxKind.PlusEqualsToken || !isLiteral(n.right))) report(n, `${prop} with a dynamic string is banned`);
    }
    ts.forEachChild(n, visit);
  };
  visit(sf);
  return out;
}

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((d) => (d.isDirectory() ? walk(join(dir, d.name)) : d.name.endsWith(".ts") ? [join(dir, d.name)] : []));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const findings = walk(process.argv[2] ?? "src").flatMap((f) => checkSource(readFileSync(f, "utf8"), f));
  for (const f of findings) console.error(`${f.file}:${f.line}: ${f.message}`);
  if (findings.length) process.exit(1);
  console.log("lint-no-eval ok");
}

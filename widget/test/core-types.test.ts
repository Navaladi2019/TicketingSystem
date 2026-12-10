// The widget declares its own copies of the forms-core types (forms-core is private). This fails `tsc` if they drift.
import { test } from "node:test";
import type * as Core from "@nava/forms-core";
import type * as Widget from "../src/render.ts";

type Same<A, B> = [A] extends [B] ? ([B] extends [A] ? true : false) : false;
const ok = <T extends true>(): T => true as T;

test("the widget's copies match forms-core", () => {
  ok<Same<Widget.JsonSchema, Core.JsonSchema>>();
  ok<Same<Widget.Kind, Core.Kind>>();
  ok<Same<Widget.Rule, Core.Rule>>();
  ok<Same<Widget.Option, Core.Option>>();
});

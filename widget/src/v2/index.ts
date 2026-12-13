// The v2 single-file module (ADR-007-A2 A2-3): <nava-records> (v1, unchanged), <nava-my-requests>, <nava-raise>, <nava-request>.
// Importing it never throws without a DOM (SSR): each element registers only where `customElements` exists and the name is free.
import "../index.ts";
import "./my-requests.ts";
import "./raise.ts";
import "./request.ts";

export { NavaRecords, NavaProblem } from "../index.ts";
export { NavaMyRequests, defineMyRequests, hrefFor, isModified } from "./my-requests.ts";
export { NavaRaise, defineRaise } from "./raise.ts";
export { NavaRequest, defineRequest } from "./request.ts";
export { ELEMENTS, EVENTS, PARTS } from "./contract.ts";
export type { NavaCreatedDetail, NavaOpenDetail, NavaCommentedDetail, NavaTransitionedDetail, PartName, EventName } from "./contract.ts";

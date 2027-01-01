import createClient from "openapi-fetch";
import type { paths } from "./generated/schema.js";

export type { paths, components, operations } from "./generated/schema.js";

/** Raw generated client; the hand-written layer (token, errors, cursors) wraps it in later tasks. */
export function createRawClient(baseUrl: string, fetch?: typeof globalThis.fetch) {
  return createClient<paths>(fetch ? { baseUrl, fetch } : { baseUrl });
}

export { createClient } from "./client.ts";
export type { ClientOptions, ListOptions, NavaClient, NavaRecord, RangeFilter, EmptyFilter, GroupList, RecordPage, EntityTypeVersion, Me, MyTimeZone, PrincipalName, TenantTimeZone, TenantTheme, RecordHistory, AuditEntryList, AuditListOptions, EntityTypeSummary, EntityTypeList, Capabilities, Comment, CommentList, RecordChange, RecordTransition, RecordTransitioned, AuditExportOptions, AuditExport, BackfillFailureList, BackfillStatus, AccessPolicy, AccessExplanation, AccessEvaluation, AccessImpact, AccessChangeRequest, AccessChangeRequestList, AccessChangeReason, TenantAccessTwoPerson, CreateEntityTypeBody, WorkflowDefinitionList, WorkflowDefinitionSummary, WorkflowBoard, WorkflowBoardCard, WorkflowBoardCardList, WorkflowRunCount, WorkflowDefinitionVersionList, WorkflowStepType, WorkflowDraftCheck, RawJson, RecordRun, RecordRunList, ClaimedTicket, GuestCode, WorkflowRun, WorkflowRunStep, WorkflowRunState } from "./client.ts";
export { PRINCIPALS_MAX_IDS } from "./client.ts";
export { NavaProblem, VersionConflict, RateLimited } from "./errors.ts";
export type { FieldError, ChangeReason, ProblemChange } from "./errors.ts";
export { SDK_VERSION } from "./version.ts";
export { describeTotal } from "./total.ts";
export type { TotalState, TotalView } from "./total.ts";
export { createPortalClient } from "./portal.ts";
export type { PortalClient, PortalClientOptions, PortalConfig, PortalConnection, PortalGuest, PortalLocation, PortalPuzzle, PortalSignIn } from "./portal.ts";

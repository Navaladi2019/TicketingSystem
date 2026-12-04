## 2026-12-04: TICK-815, the GET of an embedding client is audited as config / read, on a 200 only

- **Decided by:** the Technical Lead, on TICK-815. TICK-815: GET audit = config/read on 200 only; Technical Lead, 2026-12-04; no dissent.
- **Rule:** a 200 `GET /api/v1/embedding-clients/{client_id}` writes one entry: domain `config`, action `read` (new), subject `embedding_client`, `subject_id` the row id, `version_before` and `version_after` both the row version read, `content_sha256` that version's hash, no diff. A 403 or 404 GET writes none: PUT audits its writes, never its refusals, and a 404 has no subject to name.
- **Why `read` is new:** the R2 action list is closed (`audit_log_action_check` mirrors `audit.Actions()`), and none of its values is a read. The change is a NOT VALID plus validate pair of migrations in the style of `20261120160100` and `160200`; `audit_log_config_content_check` and the subject check are unchanged.
- **Rejected:** reusing `export` in the `audit` domain (reads as an export, and has no row id for an unknown client).
- **Dissent:** none.

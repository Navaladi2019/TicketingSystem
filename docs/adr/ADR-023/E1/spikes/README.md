# ADR-023-E1: probe of the reviewed code

**Question:** which path values and templates does the code of PR #1475 (`10c9a7bc4`, Go 1.27.5) accept that E1 must rule out?

**Run:** copy `e1_probe_test.go.txt` to `internal/connection/spec/e1_probe_test.go` on that commit, then `go test -count=1 -run TestE1 -v ./internal/connection/spec/`. The test only prints; it asserts nothing.

| Template `/issues/{id}/x`, base `/v1`, value | URL built | Path after a proxy decodes `%3B` and Tomcat reads it (from its source, not run) |
|---|---|---|
| `..;` | `/v1/issues/..%3B/x` | `/v1/x` |
| `.;` | `/v1/issues/.%3B/x` | `/v1/issues/x` |
| `;` | `/v1/issues/%3B/x` | `/v1/issues/x` |
| `;a=b` | `/v1/issues/%3Ba=b/x` | `/v1/issues/x` |
| `a;b` | `/v1/issues/a%3Bb/x` | `/v1/issues/a/x`, still in its place |

**Why the last column:** Tomcat 11.0.x, `CoyoteAdapter.java`: `parsePathParameters` removes everything from `;` to the next `/`. Then `normalize` merges `//` and resolves `/./` and `/../`. ([source](https://github.com/apache/tomcat/blob/11.0.x/java/org/apache/catalina/connector/CoyoteAdapter.java), read 2026-12-26.) Tomcat removes these parts before it decodes `%3B`, so it takes a proxy in front that decodes first.

**One template with many placeholders** (one run on a busy laptop, so only the growth matters):

| Template | Placeholders | `Validate` |
|---|---|---|
| 1,014 bytes | 206 | below the clock's resolution |
| 16,378 bytes | 2,775 | 103 ms |
| 64,995 bytes | 9,909 | 972 ms |

`parseTemplate` compares every placeholder with all earlier ones. `BuildURL` calls the same function on every call.

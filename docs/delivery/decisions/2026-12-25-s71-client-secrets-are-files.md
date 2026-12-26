## 2026-12-25: S71 (company sign-in, TICK-1506): a company's client secret is a file, not a database value
- **Decided by:** the Solution Architect on TICK-1506, on the Technical Lead's proposal. The Security & Multi-Tenancy Reviewer approved it with two additions. No erratum: RFC-039 section 3 already says "secret reference".
- **What:** the database holds only a name. The secret is a file mounted into `nava-portal` alone, at `<directory>/<tenant id>/<name>`. The tenant id comes from the sign-in's own row, never from the request.
- **Security's additions:** the tenant's folder must be a real folder, not a link, and the secret must be a regular file.
- **Rejected:** encrypted in the database (we would have to build and rotate a key that `nava-portal` holds anyway); plain text in the database (every backup would hold it); an environment variable (a restart per company); a secret store product (a new vendor).
- **Accepted:** the operator does two steps per company, one process can read every tenant's secrets (AR-TICK-176-05), and a hard link is followed (AR-TICK-1640-01).
- **Revisit when:** tenant administrators are to connect companies themselves, or a tenant has regulated data. Owner then: the Solution Architect.
- **Dissent:** none.

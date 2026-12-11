# Threat model

The first milestone assumes a trusted local operator, a private service directory on a local filesystem, and access through a loopback browser origin. The system protects administrator credentials, setup tokens, session cookies, the SQLite database, and authenticated host details.

| Threat | Existing control | Remaining work |
| --- | --- | --- |
| Web origin sends state-changing requests | Exact Origin validation, Strict cookies, JSON body for credential operations | Verify a future TLS and reverse-proxy boundary |
| Untrusted DNS name resolves to loopback | Exact Host validation | Repeat proxy testing when adding deployment modes |
| Token guessing or concurrent setup | Random token, expiration, digest, attempt limits, transaction, singleton constraint, and durable audit events | Add audit retention and review controls |
| Authenticated account exceeds its role | Explicit route permissions, live role lookup, and a role check inside the password change transaction | Extend the permission matrix as more operations are introduced |
| Database disclosure | Dedicated user, private directory and database, salted hashes, token digests | Design encrypted secrets and backups |
| Local attacker with service-user access | Service account and file permissions define the local boundary | Document host isolation and recovery options |
| Future AI tools receive hostile instructions or request unsafe operations | No AI or tool execution is active in this release | Model tool capabilities independently of model output and require explicit approval where needed |
| Availability exhaustion | Tight request timeouts, credential rate limits, and two concurrent metric samples | Load-test and document supported local workloads |

Local services on other ports can share host cookies in the browser's cookie model. Treat same-host services and browser extensions as part of the deployment boundary.

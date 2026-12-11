# Opps AI roadmap

The local Go foundation is the current release line. Later phases describe planned capabilities and their release gates. The [feature matrix](docs/FEATURE_MATRIX.md) tracks individual features.

| Phase | Area | Exit gate |
| --- | --- | --- |
| 01 | Foundation | Local app builds, starts, and responds with real state. |
| 02 | Authentication and setup | Verify durable sessions, recovery, permissions, and first-run UX. |
| 03 | Server management | Validate Linux read-only inspection before service mutations. |
| 04 | Project discovery and management | Register and discover existing projects in place. |
| 05 | Docker management | Review and enforce the Docker authorization boundary. |
| 06 | Developer workspace | Test project boundaries for file and terminal features. |
| 07 | Deployment engine | Build, deploy, and roll back supported applications. |
| 08 | Domains and networking | Validate TLS and reverse proxy updates on disposable hosts. |
| 09 | Database management | Verify least-privilege access and database restore. |
| 10 | AI integration | Verify documented account flows and session isolation. |
| 11 | MCP infrastructure tools | Verify every tool against the common approval policy. |
| 12 | RAG and knowledge base | Test retrieval quality and secret exclusion. |
| 13 | Monitoring and incidents | Measure load and validate incident state transitions. |
| 14 | AI self-healing | Verify escalation and recovery in each operating mode. |
| 15 | AI project creation | Test the application-creation lifecycle in isolated workspaces. |
| 16 | Automation | Verify persistence, cancellation, and retries in the scheduler. |
| 17 | Backups and recovery | Rehearse backup, restoration, and loss recovery. |
| 18 | Security hardening | Complete least-privilege review and security tests. |
| 19 | Installation and distribution | Exercise signed install, update, rollback, and removal. |
| 20 | Production release | Run platform, performance, security, and public release gates. |
| 21 | Future Rust edition | Prove frontend and data compatibility before runtime selection. |

## Release progression

Complete the Linux test and security gates before publishing a public alpha. Move from alpha to beta after compatibility and installer feedback, then to stable after upgrade and recovery gates pass. Publish an independent Rust edition only after parity, migration, and rollback are verified.

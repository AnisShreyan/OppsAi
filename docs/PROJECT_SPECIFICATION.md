# Product specification

Opps AI is a self-hosted control plane for existing Linux applications. Its long-term scope covers discovery, health monitoring, routine management, reviewable AI assistance, deployments, and recovery. Docker and AI runtimes are optional integrations. Existing workloads remain in place during discovery.

Version 0.1.0-dev is a local, single-host milestone. It runs unprivileged with one Go executable and a private SQLite directory. It initializes the database, issues a short-lived administrator setup token through the CLI, and serves a dashboard with authenticated host telemetry. Planned modules are listed in the roadmap and feature matrix. See [roadmap](../ROADMAP.md) and [feature matrix](FEATURE_MATRIX.md).

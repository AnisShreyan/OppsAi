# Performance

The initial targets are about 20–50 MB total idle memory, below 1% idle CPU, below 30 MB for the core binary, and below 2 seconds startup. The 512 MB minimum environment is a target awaiting Linux testing.

## Local measurements

macOS ARM64, Apple M5, Go 1.27.5, stripped embedded build, 2026-12-11. Five fresh data directories were used for startup. The timer ran from process launch to the first successful readiness poll at roughly 10 ms intervals. Idle figures are five one-second `ps` samples after readiness from the final process. The production service ran alone with its embedded database.

| Measurement | Result |
| --- | --- |
| Fresh startup to readiness | Median 14.4 ms across 5 runs, range 12.5–18.9 ms |
| Idle RSS | 17.14 MiB across 5 samples |
| Idle CPU | 0.0% in the sampled intervals |
| macOS ARM64 binary | 11,556,514 bytes |
| Linux AMD64 binary | 12,091,552 bytes, cross-compiled |
| Linux ARM64 binary | 11,337,888 bytes, cross-compiled |
| Gzipped browser CSS and JS | 3.49 kB CSS, 36.69 kB entry JS, and 6.10 kB lazy-loaded dashboard JS |
| Health handler microbenchmark | 1,379 ns/op, 2,217 B/op, 27 allocations/op |
| SQLite readiness query microbenchmark | 1,072 ns/op, 464 B/op, 10 allocations/op |

Run `make benchmark` for the Go handler and SQLite microbenchmarks. Measurements are local observations. Establish reference Linux hardware and include all helper processes in future measurements.

Add workload-specific benchmarks when modules land for continuous monitoring, log streaming, concurrent HTTP clients, representative SQLite transactions, AI runtime activation, RAG indexing, deployments, and large discovery workloads.

# Known issues and limitations

- The current HTTP access boundary is loopback. Secure remote access and TLS termination remain unvalidated.
- In-app role management, multiple accounts, and audit retention and review controls remain pending.
- Host counters are point-in-time readings. A failed sensor returns null and the dashboard displays an unavailable sample.
- The signed release lifecycle has been tested with local keys on Ubuntu 24.04 LTS AMD64 and ARM64. Debian, additional Ubuntu versions, and production signing and hosting remain unverified.
- AI integration, privileged operations, and Rust runtime switching are planned.

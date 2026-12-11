# Known issues and limitations

- The current HTTP access boundary is loopback. Secure remote access and TLS termination remain unvalidated.
- In-app role management, multiple accounts, and audit retention and review controls remain pending.
- Host counters are point-in-time readings. A failed sensor returns null and the dashboard displays an unavailable sample.
- Live Linux tests for installation and systemd, upgrade, and rollback are pending. Shell installer scaffolds fail closed until those gates are implemented.
- AI integration, privileged operations, and Rust runtime switching are planned.

# Release checklist

- [ ] Decide on a software license with the owner. MIT offers a short permissive license, Apache-2.0 adds an explicit patent grant, and AGPL-3.0 adds network-use source obligations. Evaluate distribution and hosted-use goals before choosing.
- [ ] Check name and trademark availability and approve branding.
- [ ] Provision a home for documentation, releases, signing keys, package hosting, and private security reports.
- [x] Verify the locally signed lifecycle on Ubuntu 24.04 LTS AMD64 and ARM64, including rejection of tampered inputs and recovery after failed and interrupted updates.
- [ ] Verify signed installation, upgrade, interruption, rollback, and removal on both architectures and supported distributions.
- [ ] Rehearse backup and restore. Verify ownership and private file modes under systemd.
- [ ] Complete security review, dependency audit, compatibility checks, performance benchmarks, and release notes.
- [ ] Document privacy, terms, and third-party attribution as applicable. Obtain owner approval for external publishing.

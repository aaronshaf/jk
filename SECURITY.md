# Security Policy

Report vulnerabilities privately through GitHub's "Report a vulnerability" button on the
[Security tab](https://github.com/aaronshaf/jk/security/advisories/new). Please don't open a public issue.

Only the latest release gets fixes.

jk stores Jenkins API tokens in `~/.config/jk/config.json` with owner-only permissions, and never
prints them. Tests and CI run against a local throwaway Jenkins with synthetic data only.

## Verifying a release

Release archives carry a build provenance attestation. After downloading one:

```
gh attestation verify jk_<version>_<os>_<arch>.tar.gz --repo aaronshaf/jk
```

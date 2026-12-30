# Security Policy

## Reporting a vulnerability

Please report suspected vulnerabilities privately through GitHub's private
vulnerability reporting:
<https://github.com/omerdduran/stativ/security/advisories/new>.

If private reporting is unavailable, contact the repository owner through the
contact method listed on their GitHub profile rather than opening a public
issue with exploit details. Do not include private repository contents or
credentials in reports.

Include the affected version or commit, reproduction steps, expected impact,
and any suggested mitigation. This is a small personal project maintained on a
best-effort basis.

## Supported versions

Security fixes target the latest released version and the current development
branch. Older prototype states are not supported.

## Security model in brief

- Repository contents are untrusted input. Local Git repository configuration
  and filesystem ownership are trust boundaries.
- stativ never overrides Git's `safe.directory` checks and never modifies Git
  configuration.
- Raw files and ZIP archives can contain active or previously committed
  content; static hosting response headers are the operator's responsibility.
  Use `--no-raw` and hosting hardening where appropriate.
- Markdown raw HTML is disabled; URLs are validated; `-footer` is trusted
  operator HTML.

See [docs/security.md](docs/security.md) for the detailed model and deployment
hardening examples.

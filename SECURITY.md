# Security

Please report security problems **privately**, not in a public issue: use
**Report a vulnerability** on this repository's
[Security tab](https://github.com/xorkerh/terraform-provider-plex/security).

Examples of what counts:

- the provider logging, storing or sending a Plex token where it shouldn't;
- a way to act on a server or account the token shouldn't reach;
- anything in the release or CI process that could ship a tampered build.

You'll get a reply within a week. Fixes go into the newest release.

**When you share logs** (in any issue), remove tokens first.
`TF_LOG=DEBUG` output can contain `X-Plex-Token`.

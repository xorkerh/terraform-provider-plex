# Releasing

Tags (`v*`) are the quality gate: the Terraform Registry only serves tagged
releases, and the release workflow only runs on tags. Tag only when `main` is
green, including the acceptance tests on the self-hosted `plex-blue` runner.

## Before the repo goes public (one time, v0.1.0)

The acceptance tests run on a self-hosted runner inside a home network. On a
public repo, anyone can open a pull request, and a PR's workflow files come
from the PR itself, so the guard in `test.yml` alone is not enough.

- [ ] **Fork PR approval:** Settings → Actions → General → "Approval for running
      fork pull request workflows" → **Require approval for all external
      contributors**. (API: `PUT /repos/{owner}/{repo}/actions/permissions/fork-pr-contributor-approval`
      with `{"approval_policy":"all_external_contributors"}`; GitHub refuses
      this setting while the repo is private, so it has to be done right after
      the flip.) Never approve a run from a PR that touches `.github/` without
      reading the diff.
- [ ] Confirm Actions permissions are still: allowed actions = selected
      (GitHub-owned + the four pinned third-party actions), SHA pinning
      required, default `GITHUB_TOKEN` = read.
- [ ] Fresh single-commit history (no personal data in old commits), full
      file audit.
- [ ] GPG signing key + `GPG_PRIVATE_KEY` / `PASSPHRASE` secrets for goreleaser.
- [ ] Publish on registry.terraform.io (sign in with GitHub, add the GPG
      public key, select the repo).

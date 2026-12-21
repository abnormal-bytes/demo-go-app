## What and why

<!-- What changes, and what problem it solves. Link the issue if there is one. -->

## How it was tested

<!-- Tests added or changed, and anything you ran by hand. `make verify` must pass. -->

## Checklist

Delete a line that does not apply; do not leave it unticked.

**Configuration**
- [ ] New or changed environment variables are validated at startup, listed in the README table, and mirrored in the chart values and `values.schema.json`

**Database**
- [ ] Migrations follow expand/contract: nothing is dropped or renamed in the same release that stops using it (a destructive step carries `-- migration:contract`)
- [ ] New tables and columns have a data classification and a retention answer

**Security and privacy**
- [ ] Routes that need a caller are behind the token check, and the scopes they need are checked
- [ ] No secrets, tokens or personal data in logs, metrics, errors or URLs
- [ ] Anything a browser can POST is covered by the cross-site request protection (a GET never changes state)
- [ ] New dependencies are justified and pass `govulncheck`

**Operations**
- [ ] New failure modes are visible: a log line, a metric, or an alert
- [ ] Rollout and rollback are safe (old and new versions can run side by side)
- [ ] Docs updated if behaviour or configuration changed

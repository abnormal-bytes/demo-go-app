# Runbook Templates

Use these as starting points for service-specific operational runbooks.

## Incident Template

- declare severity and incident commander
- identify affected user path, environment, and current version
- confirm `healthz`, `readyz`, logs, metrics, and recent deploy status
- contain blast radius before broad remediation
- record timeline, hypothesis, mitigation, and follow-up actions

## Rollback Template

- identify the last known good version
- verify schema compatibility before rollback
- restore prior image or deployment spec
- confirm readiness, key smoke tests, and error-rate recovery
- capture rollback reason and corrective work

## Degraded Mode Template

- define which dependencies or features may be disabled
- prefer read-only or cached behavior over total outage when safe
- document user-visible behavior changes
- define max tolerated duration for degraded operation
- define explicit exit criteria to return to full service

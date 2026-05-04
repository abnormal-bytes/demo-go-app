# Release and Review Expectations

## Branch Protection

Recommended defaults:

- require pull requests for protected branches
- require passing CI before merge
- require resolved review comments before merge
- block force pushes to protected branches

## Required Review

Use at least one reviewer for normal changes and higher review depth for:

- auth and session changes
- network exposure changes
- database schema or migration changes
- security middleware or logging changes

## Release Tags

Use immutable version tags, for example:

- `v0.1.0`
- `v0.1.1`

Tag releases from reviewed commits on the protected default branch.

## Changelog

Keep a human-readable changelog that records:

- user-visible behavior changes
- operational changes
- security-relevant fixes
- migration or rollback notes

## Supply Chain

When registry and signing infrastructure are available, releases should also
produce:

- dependency and secret scan results
- an SBOM artifact
- container vulnerability scan results
- signed artifacts and provenance attestations

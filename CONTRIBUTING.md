# Contributing

This repository is the starting point for new services, so a change here reaches
every service that is created from it afterwards. Keep that in mind: prefer small,
boring, well-tested changes, and say in the pull request what existing services
should do to pick the change up.

## Making a change

1. Open an issue or a draft pull request first for anything larger than a fix.
2. Follow the Conventions section of the [README](README.md). The principle:
   everything in the template is exercised by a test, or it is deleted.
3. Run `make verify` (format, tests with the race detector and a coverage floor,
   lint, vulnerability and security scans). If you touch the chart, the Terraform,
   or the clone tool, also run `make chart-lint chart-validate`, `make terraform-check`
   and `make clone-test`.
4. Fill in the pull request template.

## Maintainer

[@cwoz117](https://github.com/cwoz117) reviews changes (see `.github/CODEOWNERS`).
Report security problems as described in [SECURITY.md](SECURITY.md), not in an issue.

## License

By contributing you agree that your contribution is licensed under the
[MIT license](LICENSE) of this repository.

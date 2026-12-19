# Security

humanizer is a CLI and an MCP server that runs on one macOS machine and works
on text you give it. It runs offline, except for the model backends you
configure for `judge`, `scan --holistic` and the networked `rewrite`
backends. A bug that lets humanizer read, change, or run more than its docs
say it should still counts as a security issue. So does anything that sends
text somewhere the docs don't name.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting: open the Security tab of this
repository and choose "Report a vulnerability". That keeps the details out of
the public issue list until a fix has shipped.

Include the output of `humanizer version -o json` and steps to reproduce.

## What to expect

This is a one-person project. Reports get an acknowledgement within a week.
Fixes ship as a normal release, with a line in the CHANGELOG.

## Supported versions

Only the latest release gets fixes. Releases are tagged `vX.Y.Z`.

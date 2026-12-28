---
id: ai-security-advisory
label: likely_ai
bucket: ai
split: test
source: generated
license: generated for this eval
generator: anthropic/claude-sonnet-5.5 via OpenRouter chat completions, 2026-12-28
words: 180
notes: Security advisory with bold field labels. Added for the clarity eval: session tokens become session identifiers. Prompt was Write a security advisory for a bug where a web framework leaked session tokens in its logs. About 200 words. Output only the advisory, nothing else.
---
**Security Advisory: Session Token Exposure in Application Logs**

**Advisory ID:** SA-2024-007
**Severity:** High (CVSS 7.5)
**Affected Versions:** 3.2.0 through 3.8.4
**Fixed Versions:** 3.8.5 and later

**Summary**

A vulnerability in the framework's request logging middleware causes session tokens to be written in plaintext to application logs. When debug or verbose logging is enabled, the full contents of the `Cookie` and `Set-Cookie` headers are recorded, including session identifiers.

**Impact**

Anyone with read access to log files or log aggregation systems may extract valid session tokens and impersonate authenticated users. This risk is amplified where logs are shipped to third-party services or retained for extended periods. No remote exploitation is possible without log access.

**Mitigation**

Upgrade to version 3.8.5 or later, which redacts sensitive headers by default. If immediate upgrade is not possible, disable verbose logging or configure a header filter to exclude `Cookie` and `Set-Cookie`.

**Recommended Actions**

1. Upgrade to the patched release.
2. Invalidate all active sessions.
3. Purge or sanitize existing logs containing tokens.
4. Review log access permissions.

**Credit**

Reported by an external researcher through our coordinated disclosure program.

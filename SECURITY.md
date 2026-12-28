# Security policy

**English** | [简体中文](SECURITY.zh-CN.md)

Aleph holds tokens for your files, servers and agents. Please report security issues **privately**, not in a public issue.

## How to report

Use GitHub's private vulnerability reporting (the repository's Security → Report a vulnerability).
Include the affected version, steps to reproduce, and the impact you believe it has.

## What matters most

- Getting past sign-in, or past the authenticator code required for sensitive settings.
- Tokens, keys, account passwords or session cookies appearing in API responses, logs or requests to the wrong address.
- Using another session’s book download, or retaining access to a queue or inbox after its source or drive credentials change.
- Content from files, agents or outside services running as code in the page.
- Reading files outside the data directory, or making Aleph reach addresses it shouldn't.

Aleph has not had an external security review. If you put it on the public internet, serve it over HTTPS and keep it up to date.

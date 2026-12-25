# Security

## Report a problem

Please don't open a public issue. Send [a private report](https://github.com/momoElbn/vramless/security/advisories/new) instead: only the maintainer can read it.

Say what could happen, how to reproduce it, and the version (`vramless version`). Leave out your keys and your AWS account number.

Vramless is maintained by one person. There is no guaranteed response time and no bounty.

## Supported versions

Only the [latest release](https://github.com/momoElbn/vramless/releases/latest) gets fixes.

## What matters most

- Reaching someone's GPU or gateway without the key.
- A key or a prompt ending up in a file, a log or another service.
- AWS permissions wider than Vramless needs.
- A GPU that keeps running, and billing, when it should be off.

[How Vramless is built](docs/architecture/README.md) shows the network and each step of a request.

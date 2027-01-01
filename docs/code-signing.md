# Code signing policy

> Part of the [Vramless documentation](../README.md#documentation).

**Today the Windows programs aren't signed**, so Windows says that it doesn't know the publisher. `checksums.txt` in each [release](https://github.com/momoElbn/vramless/releases) has the SHA-256 of every download. The macOS app is signed without a certificate from Apple.

This is how a release is signed once Vramless has a certificate:

- **What is signed.** Only the programs made from this repository: `vramless.exe`, `vramless-app.exe` and the setup programs. Each says "Vramless" and the release's version in its properties.
- **Where they come from.** GitHub's servers build every release from its tag, with the steps in [`release.yml`](../.github/workflows/release.yml). Nothing built on someone's own computer is signed.
- **Who may do what.**
  - Committers and reviewers: [momoElbn](https://github.com/momoElbn). A change from anyone else is reviewed by them before it is merged.
  - Approvers: [momoElbn](https://github.com/momoElbn). They approve the signature of each release.
- **Privacy.** Vramless has no servers and no telemetry. The [privacy page](https://vramless.com/privacy/) says where your prompts go with each setup.
- **Changes to your computer.** [Install, upgrade and remove](install.md) says what Vramless adds, and how to remove all of it.

Found a signed program that shouldn't be, or a download that doesn't match its checksum? [Open an issue](https://github.com/momoElbn/vramless/issues).

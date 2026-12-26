# Contributing to Vramless

Thank you for helping. Bug reports, tests on your own machine, documentation and code are all welcome.

## Pick something

- [Good first issues](https://github.com/momoElbn/vramless/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22) are small and explained.
- [Help wanted](https://github.com/momoElbn/vramless/issues?q=is%3Aissue+is%3Aopen+label%3A%22help+wanted%22) lists what the author can't do alone. Issues marked `needs-aws` use your own AWS account, which bills you.
- [v1.0.0](https://github.com/momoElbn/vramless/milestone/1) is the bigger work ahead. Say in the issue that you're starting, so that two people don't do the same thing.

For a new idea, open an issue before you write a lot of code.

## Make a change

1. Fork the repository and create a branch.
2. Build and test. No AWS account is needed:

   ```sh
   make build
   make lint test
   ```

   [Development](docs/development.md) has the rest, with a full run on your laptop.
3. Open a pull request that says what changed and how you tested it. Keep it to one subject.

## Rules

- **Tests come with the code.** Tests never call AWS: use the fakes in `internal/awsx/awsfake`.
- **No number without a measurement.** A speed or a cost in the docs, the site or the code comes from a file in `bench/results/`.
- **No secrets.** Keys never go in files, logs or issues. Check your output for keys and AWS account numbers before you paste it.
- **Everything created in AWS is tagged**, and `vramless down --remove` deletes it.
- **Say what you ran.** If you couldn't test something on AWS, write that in the pull request. It doesn't block you.
- **Documents copied to `docs/architecture/`:** run `make docs` after you edit `PLAN.md` or `VRAMLESS.md`.

[PLAN.md](PLAN.md) has the full plan and the contracts between the parts. [docs/decisions.md](docs/decisions.md) says why things are the way they are. If you work with a coding agent, it should read [CLAUDE.md](CLAUDE.md) first. You are responsible for what it writes.

## License

Vramless is under [Apache-2.0](LICENSE), and so are the contributions you send. Everyone follows the [code of conduct](CODE_OF_CONDUCT.md).

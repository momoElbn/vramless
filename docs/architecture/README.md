# Architecture

> Part of the [Vramless documentation](../../README.md#documentation).

Three views of a GPU stack: what is where, how the network is closed, and what happens to one request. Click a diagram to see it full size. The images are in [docs/diagrams](../diagrams/); a change to the design updates them in the same pull request.

The other files in this folder are copies of [PLAN.md](../../PLAN.md) and [VRAMLESS.md](../../VRAMLESS.md), made by `make docs`.

## Components

[![Components: opencode, the gateway and usage.db on your laptop; the Auto Scaling group, the Spot GPU instance, S3, SSM, DynamoDB and Bedrock in your AWS account; OpenRouter or your own API outside it](../diagrams/components.png)](../diagrams/components.png)

- The **gateway** is part of the `vramless` program and runs as a service of your user account.
- The **agent** is a second small program on the GPU machine. It ends TLS, checks the key, reports its state, and sets the group back to zero when nobody uses it.
- A **frontier-only** stack has only the gateway, its key in SSM and the frontier model.

## Network

[![Networking: port 443 in from your address only, through the internet gateway to the Spot GPU instance; 443 out to AWS APIs and the container registry; the weights through an S3 gateway endpoint](../diagrams/networking.png)](../diagrams/networking.png)

- No NAT gateway, load balancer or Elastic IP, so the network costs nothing while the GPU is off.
- No SSH, no key pair, and IMDSv2 only.
- The laptop accepts one certificate: the one whose fingerprint the agent wrote to SSM.
- On a team's stack, the security group holds the address of each member seen in the last 24 hours.

## One request

The numbers are the ones used in [the flow tests](../flow-tests.md) and in the code.

[![One request flow: the key check, the choice of model, the GPU's state, the cold policy, the GPU's answer or the frontier model's, and the usage record](../diagrams/one-request-flow.png)](../diagrams/one-request-flow.png)

Two things happen on the GPU machine without a request:

- **AWS takes it back.** ⑬ AWS gives about two minutes' notice. ⑭ The agent says it is draining, refuses new requests and finishes the running ones. Auto Scaling starts a replacement.
- **Nobody uses it.** ⑰ After 15 minutes without a request, ⑱ the agent sets the group to zero, and the GPU stops billing.

If the frontier model and its backups all refuse, a request for the GPU's model waits for the GPU instead of failing. A request for the hybrid model gets the provider's error, because it is never moved to another model without your knowing.

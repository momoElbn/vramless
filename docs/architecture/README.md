# Architecture

> Part of the [Vramless documentation](../../README.md#documentation).

Three views of a GPU stack: what is where, how the network is closed, and what happens to one request. They are text, drawn by GitHub, so a change to the design changes them in the same pull request.

The other files in this folder are copies of [PLAN.md](../../PLAN.md) and [VRAMLESS.md](../../VRAMLESS.md), made by `make docs`.

## Components

```mermaid
flowchart LR
    subgraph laptop["Your laptop"]
        oc["opencode"]
        gw["vramless<br/>CLI and gateway"]
        db[("usage.db<br/>tokens and cost")]
    end
    subgraph aws["Your AWS account"]
        asg["Auto Scaling group<br/>0 or 1 instance"]
        subgraph gpu["Spot GPU instance"]
            agent["vramless-agent"]
            engine["Model server<br/>vLLM or Strata"]
        end
        s3[("S3<br/>weights and Terraform state")]
        ssm["SSM<br/>keys, certificate fingerprint"]
        ddb[("DynamoDB<br/>team stacks only")]
        br["Amazon Bedrock"]
    end
    other["OpenRouter or your own API<br/>optional"]

    oc -->|"127.0.0.1:4141"| gw
    gw --> db
    gw -->|"HTTPS 443"| agent
    agent --> engine
    gw -->|"wake"| asg
    asg --> gpu
    s3 -->|"weights"| gpu
    ssm --- agent
    ssm --- gw
    gw -.->|"members, usage"| ddb
    gw -.->|"fallback, hybrid"| br
    gw -.-> other
```

- The **gateway** is part of the `vramless` program and runs as a service of your user account.
- The **agent** is a second small program on the GPU machine. It ends TLS, checks the key, reports its state, and sets the group back to zero when nobody uses it.
- A **frontier-only** stack has only the gateway, its key in SSM and the frontier model.

## Network

```mermaid
flowchart LR
    you["Your laptop<br/>one public address"]
    subgraph vpc["VPC 10.42.0.0/16"]
        igw["Internet gateway"]
        subgraph subnets["A public subnet in each zone, up to six"]
            subgraph sg["Security group"]
                gpu["Spot GPU instance<br/>public address while it runs"]
            end
        end
        s3e["S3 gateway endpoint"]
    end
    s3[("S3 weights bucket")]
    out["AWS APIs, container registry,<br/>Hugging Face for the first copy"]

    you -->|"443 in, from your address only"| igw
    igw --> gpu
    gpu -->|"443 out"| igw
    igw --> out
    gpu --> s3e
    s3e --> s3
```

- No NAT gateway, load balancer or Elastic IP, so the network costs nothing while the GPU is off.
- No SSH, no key pair, and IMDSv2 only.
- The laptop accepts one certificate: the one whose fingerprint the agent wrote to SSM.
- On a team's stack, the security group holds the address of each member seen in the last 24 hours.

## One request

The numbers are the ones used in [the flow tests](../flow-tests.md) and in the code.

```mermaid
flowchart TD
    req(["Request from opencode"]) --> n1{"① Key valid?"}
    n1 -->|no| e401["401"]
    n1 -->|yes| hy{"Which model?"}
    hy -->|"the hybrid model"| hyb["The plan agent's frontier model,<br/>no backups"]
    hy -->|"the GPU's model"| n2{"② GPU state?"}

    n2 -->|"ready, but full"| front
    n2 -->|ready| n3["③ Forward over pinned TLS"]
    n3 --> n4["④ Agent resets its idle timer<br/>and passes it on"]
    n4 --> n5["⑤ Model answers"]
    n5 --> n6["⑥ Stream back unchanged"]

    n2 -->|cold| n7["⑦ Wake the GPU, once"]
    n7 -.-> n8["⑧ Auto Scaling launches a Spot GPU"]
    n8 -.-> n9["⑨ Weights load, then the state is ready"]
    n7 --> pol{"Cold policy?"}
    n2 -->|warming| pol
    n2 -->|"⑮ draining"| pol
    pol -->|fallback| front["⑩ Frontier model,<br/>then its backups"]
    pol -->|wait| n11["⑪ Hold the request until ready"]
    pol -->|error| e503["503 with Retry-After"]
    n11 --> n3
    front --> n12["⑫ Stream back"]
    hyb --> n12

    n5 -->|"stream breaks"| n16{"⑯ First token<br/>already sent?"}
    n16 -->|no| front
    n16 -->|yes| eerr["Error event, never a retry"]

    n6 --> n19["⑲ Record tokens, time and cost"]
    n12 --> n19
```

Two things happen on the GPU machine without a request:

- **AWS takes it back.** ⑬ AWS gives about two minutes' notice. ⑭ The agent says it is draining, refuses new requests and finishes the running ones. Auto Scaling starts a replacement.
- **Nobody uses it.** ⑰ After 15 minutes without a request, ⑱ the agent sets the group to zero, and the GPU stops billing.

If the frontier model and its backups all refuse, a request for the GPU's model waits for the GPU instead of failing. A request for the hybrid model gets the provider's error, because it is never moved to another model without your knowing.

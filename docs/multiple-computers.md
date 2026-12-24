> Part of the [Vramless documentation](../README.md#documentation).

# More than one computer

A GPU stack lives in your AWS account, so any computer signed in to that account can use it. Set it up on one, and run `vramless up`, `status` and `down` on the others. Nothing is copied between them.

```sh
# on the second computer
aws sso login                # or whatever signs you in to the same account
vramless init                # the questions; use the same region as on the first one
vramless up                  # finds the stack, makes nothing new, starts the gateway here
```

`up` on the second computer does not set the stack up again. It reads what the first one set up, plans against it, and only asks (and changes the stack for both computers) if what you chose here differs: a different model or idle timeout, for example. `vramless down` turns the GPU off for everyone. `vramless down --remove` deletes the stack from either computer, and the next `up` anywhere sets it up again.

On a **team** stack (`vramless up --tier team`) several people share the GPU, so `vramless down` only disconnects your computer: the GPU stays on for the others and turns itself off when everyone is idle. `vramless team leave` gives up your place, and `vramless down --remove` deletes the stack for the whole team.

## Several people, each with their own GPU

A stack has one GPU. People who share an AWS account but not a GPU use a stack each, with a name of its own:

```sh
vramless up --tier budget --stack solo-alice
vramless up --tier premium --stack solo-bob
```

You rarely need to type the name. When the account already has a stack that this computer doesn't know, `init` and `up` ask whether it is yours, and set up `solo-<your login>` if it isn't. When AWS has no Spot capacity for a team's GPU, `up` offers a Budget or Premium GPU of your own, on such a stack, and you stay on the team: `vramless up --tier team --stack <the team's stack>` goes back to it.

Don't use one person's stack from two people's computers: each `up` lets in only the computer that ran it, and `down` turns the GPU off for both. With `--yes`, or without a terminal, nothing is asked, so pass `--stack`.

All the stacks of an account share its Spot vCPU quota for G and VT instances in the region, and each has its own network, which counts towards the region's VPC quota. When a team member is offered a GPU of their own, the question says if the Spot quota has no room for it now.

## A stack with no GPU

A stack with no GPU (`gpu: "off"`) has no Terraform and no state, so it already works the same way on every computer: run `vramless init --gpu off` and `up` on each.

## How it works

The stack's Terraform state is an object in a bucket of your account, `vramless-<account-id>-<region>-state`, which `up` makes the first time. Next to it are a lock (so two `up`s at the same time can't both change the stack: the second waits, or stops and says so) and a copy of the variables the stack was last applied with. The bucket is versioned, encrypted, closed to the public and to plain HTTP, and tagged like everything else Vramless makes, so `make cloud-leaks` lists it. It holds a few small files, and `vramless down --remove` deletes the stack's files from it. `vramless down --remove --purge` also deletes the bucket, once no stack has a state in it.

Your AWS permissions need to cover that bucket: creating it and setting its versioning, encryption, public-access block, policy and tags, and reading, writing and deleting objects in it. If you could already run `up`, you very likely can.

## What is shared, and what is not

| Shared (in your AWS account) | On each computer |
| --- | --- |
| the stack: instances, network, role, logs | `~/.vramless/config.yaml` |
| the Terraform state and the variables last applied | the gateway service and opencode's config |
| the API key and the weights | the usage database: `vramless cost` and the session report cover the sessions of the computer you run them on |

Use the **same region** on every computer. The state bucket is per region, so a computer set to another region looks for the stack there, doesn't find it, and its `up` would try to set up a second one.

## Moving to this version from an older one

An older Vramless kept the state in a file in `~/.vramless/stacks/<stack>/` on the computer that ran `up`. The first `vramless up` (or `down --remove`) with this version on that computer moves it to S3, says so, and renames the old file `terraform.tfstate.moved-to-s3`. Do that on the first computer before you use the stack from another one. Until then, `up` on the second computer stops and tells you:

> stack "dev" is already set up in AWS …, but there is no Terraform state for it in S3

Run `vramless up` on the computer that set it up, then try again.

## When it stops

- **"…has a state in S3 and an older one on this computer"**: both exist, and Vramless won't pick one. The one in S3 is what other computers use. If the file on this computer is out of date, move it away and run the command again.
- **"…holds N resources and not that group"**: an earlier failed attempt left them (a second computer that tried to set the stack up with an older version). `vramless down --remove` deletes what that attempt made, and the stack's API key with it. Or give this computer a stack of its own: `$env:VRAMLESS_STACK = "name"` in PowerShell, `export VRAMLESS_STACK=name` elsewhere, then `vramless init`.
- **"Error acquiring the state lock"** (from Terraform): another computer is running `up` or `down` on the stack. Wait for it. If it was interrupted and the lock stayed, the lock is the object `<stack>/terraform.tfstate.tflock` in the state bucket; delete it once you are sure nothing is running.
- A state removed or damaged by mistake can be put back from the bucket's earlier versions, which it keeps.

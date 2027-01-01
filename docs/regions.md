> Part of the [Vramless documentation](../README.md#documentation).

# Regions

A GPU stack runs in one AWS region, in your account. Vramless offers four:

| Region | Where |
|---|---|
| `ca-central-1` (default) | Canada (Montreal) |
| `us-east-1` | US (Virginia) |
| `us-east-2` | US (Ohio) |
| `us-west-2` | US (Oregon) |

Canada is where Vramless has been tested on real GPUs. The US regions use the same setup and pass the same automated tests, but only two models have run there so far: Muse Glimmer 1.5, on December 25, 2026, on a Team GPU and on a Budget GPU, each in Ohio (`us-east-2`) and Virginia (`us-east-1`), and Mistral 5 Nano, on January 1, 2027, on a Team GPU in Virginia.

## Compare them

```sh
vramless scores
```

For each GPU type of each tier it shows AWS's **Spot placement score**, from 1 (AWS is unlikely to have one for you) to 10 (very likely), and the Spot price an hour now. Scores are AWS's estimate at that moment, not a promise, and they change during the day. It also shows your account's **Spot quota** for these GPUs in each region.

## Ask for the quota early

A quota counts for one region only, and a new account often has 0. `vramless scores` links to the page where you ask AWS for more. The answer takes minutes to days. Ask for at least the vCPUs of the GPU you want: 8 for a `2xlarge`, 16 for a `4xlarge`. Twice that lets a new GPU start while the last one is still stopping.

## Choose one

```sh
vramless init --region us-east-1
```

Without the flag, `init` asks for any stack that isn't in AWS yet. A stack that exists can't move: give the one in the other region its own name (`--stack`), or delete the first with `vramless down --remove` and run `init` again. `vramless down` alone only turns the GPU off. A team has to use the same region: each person chooses the one the team's stack is in.

## When data has to stay in Canada

Choose `ca-central-1`. The GPU, the weights and what you send to the GPU stay in that region. Some GPUs score lower there at times, or cost more, so compare the tiers as well as the regions.

Frontier models are separate, and by default their requests may be processed in the US. To keep them out:

- `--fallback off` and `--hybrid off` send everything to your GPU, or
- `routing: country` in the stack's config uses only models with a Canadian route, and refuses the others.

`vramless init` and `up` name the regions a frontier model's requests may be processed in.

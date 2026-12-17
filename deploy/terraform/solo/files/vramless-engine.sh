#!/bin/bash
# Runs the model's engine, vLLM, llama.cpp or Strata, in Docker once the
# agent says the weights are ready. Reads /etc/vramless/boot.env (through
# systemd) and /etc/vramless/engine.args.
set -euo pipefail

ready="${VRAMLESS_WEIGHTS_READY:-/run/vramless/weights-ready}"

# `vramless up` copies a GPU model's weights on a CPU instance from this same
# template: the agent does the copy, and there is no GPU to run the engine on.
if [[ $VRAMLESS_ACCELERATOR == gpu ]] && ! grep -qsx 0x10de /sys/bus/pci/devices/*/vendor; then
  echo "no NVIDIA GPU on this instance: it only copies the weights, the engine isn't started"
  exit 0
fi

# Pull while the agent fetches the weights, and tell it when the image is
# there: the file's time is boot.image in its /healthz.
docker image inspect "$VRAMLESS_ENGINE_IMAGE" >/dev/null 2>&1 || docker pull --quiet "$VRAMLESS_ENGINE_IMAGE"
mkdir -p "$(dirname "$ready")"
touch "$(dirname "$ready")/image-ready"

until [[ -e $ready ]]; do sleep 2; done

mapfile -t args </etc/vramless/engine.args

imds=http://169.254.169.254/latest
token=$(curl --fail --silent --show-error -X PUT -H 'X-aws-ec2-metadata-token-ttl-seconds: 60' "$imds/api/token")
instance=$(curl --fail --silent --show-error -H "X-aws-ec2-metadata-token: $token" "$imds/meta-data/instance-id")

hardware=()
# What follows the image: the engine's args and where it listens.
engine_cmd=("${args[@]}" --host 0.0.0.0 --port 8000)
case $VRAMLESS_ENGINE in
  vllm)
    if [[ $VRAMLESS_ACCELERATOR == gpu ]]; then
      # A first start can compile kernels for longer than vLLM's 600 s ready
      # timeout (vLLM's Qwen4 recipe, known issues); the agent's boot timeout
      # still ends a start that never finishes.
      hardware=(--gpus all --ipc=host --env VLLM_ENGINE_READY_TIMEOUT_S=3600)
    else
      # What vLLM's CPU image asks for.
      hardware=(--shm-size=4g --cap-add=SYS_NICE --security-opt seccomp=unconfined --env VLLM_CPU_KVCACHE_SPACE=2)
    fi
    ;;
  llamacpp)
    # llama.cpp reads the files the agent copied to this instance's disk.
    [[ $VRAMLESS_ACCELERATOR == gpu ]] && hardware=(--gpus all)
    hardware+=(--volume "$VRAMLESS_MODEL_DIR:/models:ro")
    ;;
  strata)
    # Strata's image takes its settings from the environment (the args are
    # NAME=value) and serves nothing without a key: one is made for this
    # boot, readable by root only, and the agent sends it. It finds the
    # model's files by name in one folder (MODEL_PATH): links to the copies
    # the agent made. What it prepares from them goes to /data, on the same
    # disk (wiped with the instance, like the copies).
    [[ $VRAMLESS_ACCELERATOR == gpu ]] && hardware=(--gpus all)
    key=${VRAMLESS_ENGINE_KEY:?VRAMLESS_ENGINE_KEY is not set}
    if [[ ! -s $key ]]; then
      (umask 077 && mkdir -p "$(dirname "$key")" && od -An -N24 -tx1 /dev/urandom | tr -d ' \n' >"$key")
    fi
    files=$VRAMLESS_MODEL_DIR/.strata-files
    data=$VRAMLESS_MODEL_DIR/.strata-data
    rm -rf "$files"
    mkdir -p "$files" "$data"
    while IFS= read -r -d '' f; do
      ln -sf "/models/${f#"$VRAMLESS_MODEL_DIR"/}" "$files/${f##*/}"
    done < <(find "$VRAMLESS_MODEL_DIR" \( -path "$files" -o -path "$data" \) -prune -o -type f -print0)
    # The catalog's links: names Strata looks for that the copies don't have.
    while read -r name file; do
      [[ -n $name ]] && ln -sf "/models/$file" "$files/$name"
    done </etc/vramless/engine.links
    hardware+=(--volume "$VRAMLESS_MODEL_DIR:/models:ro" --volume "$data:/data"
      --volume "$key:/run/secrets/engine-key:ro"
      --env MODEL_PATH=/models/.strata-files --env API_KEY_FILE=/run/secrets/engine-key --env PORT=8000
      --ulimit memlock=-1:-1 --shm-size 2g)
    for a in "${args[@]}"; do
      hardware+=(--env "$a")
    done
    engine_cmd=()
    ;;
  *)
    echo "unknown engine $VRAMLESS_ENGINE" >&2
    exit 1
    ;;
esac

docker rm --force engine >/dev/null 2>&1 || true

# Only the agent on this machine can reach the engine: it is published on
# loopback.
exec docker run --rm --name engine "${hardware[@]}" \
  --publish 127.0.0.1:8000:8000 \
  --env AWS_DEFAULT_REGION="$VRAMLESS_REGION" \
  --log-driver awslogs \
  --log-opt awslogs-region="$VRAMLESS_REGION" \
  --log-opt awslogs-group="$VRAMLESS_LOG_GROUP" \
  --log-opt awslogs-stream="$VRAMLESS_ENGINE/$instance" \
  "$VRAMLESS_ENGINE_IMAGE" "${engine_cmd[@]}"

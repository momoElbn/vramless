#!/bin/bash
# Runs vLLM in Docker once the agent says the weights are in S3. Reads
# /etc/vramless/boot.env (through systemd) and /etc/vramless/vllm.args.
set -euo pipefail

ready="${VRAMLESS_WEIGHTS_READY:-/run/vramless/weights-ready}"

# Pull while the agent mirrors the weights, and tell it when the image is
# there: the file's time is boot.image in its /healthz.
docker image inspect "$VRAMLESS_VLLM_IMAGE" >/dev/null 2>&1 || docker pull --quiet "$VRAMLESS_VLLM_IMAGE"
mkdir -p "$(dirname "$ready")"
touch "$(dirname "$ready")/image-ready"

until [[ -e $ready ]]; do sleep 2; done

mapfile -t args </etc/vramless/vllm.args

imds=http://169.254.169.254/latest
token=$(curl --fail --silent --show-error -X PUT -H 'X-aws-ec2-metadata-token-ttl-seconds: 60' "$imds/api/token")
instance=$(curl --fail --silent --show-error -H "X-aws-ec2-metadata-token: $token" "$imds/meta-data/instance-id")

if [[ $VRAMLESS_ACCELERATOR == gpu ]]; then
  hardware=(--gpus all --ipc=host)
else
  # What vLLM's CPU image asks for.
  hardware=(--shm-size=4g --cap-add=SYS_NICE --security-opt seccomp=unconfined --env VLLM_CPU_KVCACHE_SPACE=2)
fi

docker rm --force vllm >/dev/null 2>&1 || true

# Only the agent on this machine can reach vLLM: it is published on loopback.
exec docker run --rm --name vllm "${hardware[@]}" \
  --publish 127.0.0.1:8000:8000 \
  --env AWS_DEFAULT_REGION="$VRAMLESS_REGION" \
  --log-driver awslogs \
  --log-opt awslogs-region="$VRAMLESS_REGION" \
  --log-opt awslogs-group="$VRAMLESS_LOG_GROUP" \
  --log-opt awslogs-stream="vllm/$instance" \
  "$VRAMLESS_VLLM_IMAGE" "${args[@]}" --host 0.0.0.0 --port 8000

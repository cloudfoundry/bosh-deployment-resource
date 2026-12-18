#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
work_dir=$(mktemp -d)
started=false
export RESOURCE_IMAGE="bosh-deployment-resource:acceptance"
export IBOSH="$work_dir/ibosh"
export BOSH_BIN="$work_dir/bosh"
# Digest of the instant-bosh image published from main; the revision is not labeled.
export INSTANT_BOSH_IMAGE="ghcr.io/rkoster/instant-bosh@sha256:369a5250348f9a9b0882e284b8d29cdfa234940a5672f20bc00c6b692d792222"
# Light stemcell image that ibosh would otherwise upload during start.
STEMCELL_IMAGE="ghcr.io/cloudfoundry/ubuntu-noble-stemcell:latest"

# Print the latest Director task, which the container log tail does not cover.
print_latest_task() {
  local env task_id
  env=$(timeout 30 "$IBOSH" docker print-env) || return
  eval "$env"
  timeout 30 "$BOSH_BIN" tasks --recent=5 --all
  task_id=$(timeout 30 "$BOSH_BIN" tasks --recent=1 --all --json | jq -r '.Tables[0].Rows[0].id')
  if [[ -n "$task_id" && "$task_id" != null ]]; then
    timeout 30 "$BOSH_BIN" task "$task_id" --debug | tail -n 100
  fi
}

# The Docker CPI pulls the stemcell image without a timeout, so a stalled pull
# blocks the upload task forever. Pull it on the host first, bounded and retried.
pull_stemcell_image() {
  local attempt
  for attempt in 1 2 3; do
    if timeout --kill-after=10 180 docker pull --quiet "$STEMCELL_IMAGE"; then
      return 0
    fi
    echo "Pulling $STEMCELL_IMAGE failed (attempt $attempt of 3)" >&2
    sleep 10
  done
  return 1
}

cleanup() {
  local result=$?
  trap - EXIT
  set +e
  if [[ "$started" == true ]]; then
    if [[ "$result" != 0 ]]; then
      "$IBOSH" docker logs --tail 120
      (print_latest_task)
    fi
    "$IBOSH" docker destroy --force
  fi
  rm -rf "$work_dir"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

bash "$repo_dir/.github/acceptance/preflight.sh"

docker build --platform linux/amd64 \
  --build-arg "go_version=$(awk '/^go / {print $2}' "$repo_dir/go.mod")" \
  -f "$repo_dir/.github/acceptance/Dockerfile" -t "$RESOURCE_IMAGE" "$repo_dir"

# The v0.3 release predates the docker subcommands, so build a pinned main commit.
git clone --quiet https://github.com/rkoster/instant-bosh.git "$work_dir/instant-bosh"
git -C "$work_dir/instant-bosh" checkout --quiet e1f2a43442c91cae69c7eb12e334921c37ecc2ea
docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp -e GOFLAGS=-buildvcs=false \
  -v "$work_dir/instant-bosh:/src" -w /src golang:1.25 go build -o /src/ibosh ./cmd/ibosh
mv "$work_dir/instant-bosh/ibosh" "$IBOSH"

curl --fail --location --retry 3 \
  https://github.com/cloudfoundry/bosh-cli/releases/download/v7.11.0/bosh-cli-7.11.0-linux-amd64 \
  -o "$BOSH_BIN"
printf '%s  %s\n' 3ad84c3967672070b7f70f91f8da76abcbb604d588787b4f98457338cc9fc8d2 \
  "$BOSH_BIN" | sha256sum --check
chmod +x "$BOSH_BIN"

# The Director's pre-start hook chgrps the bind-mounted host socket to GID 1000.
sudo setfacl -m "u:$(id -u):rw" /var/run/docker.sock

pull_stemcell_image

started=true
timeout --kill-after=30 900 "$IBOSH" docker start --image "$INSTANT_BOSH_IMAGE" \
  --skip-stemcell-upload
timeout --kill-after=30 300 "$IBOSH" docker upload-stemcell "$STEMCELL_IMAGE"
timeout --kill-after=30 1200 bash "$repo_dir/.github/acceptance/test-resource.sh"

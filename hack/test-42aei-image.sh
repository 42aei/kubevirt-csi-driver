#!/bin/sh
# Builds Dockerfile.42aei, which runs the unit tests, and checks the image.
# The image stays behind as $IMAGE.
set -eu

IMAGE="${IMAGE:-kubevirt-csi-driver:42aei-test}"

cd "$(dirname "$0")/.."

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

base=$(sed -n 's/^FROM \(quay\.io\/[^ ]*\)$/\1/p' Dockerfile.42aei)
[ -n "$base" ] || fail "no upstream image in Dockerfile.42aei"

docker build --platform linux/amd64 --provenance=false \
	--build-arg "git_sha=$(git rev-parse HEAD)" \
	-f Dockerfile.42aei -t "$IMAGE" .
docker pull --quiet --platform linux/amd64 "$base"

entrypoint() { docker image inspect --format '{{json .Config.Entrypoint}}' "$1"; }
user() { docker image inspect --format '{{.Config.User}}' "$1"; }
layers() { docker image inspect --format '{{range .RootFS.Layers}}{{println .}}{{end}}' "$1" | sed '/^$/d'; }

base_entrypoint=$(entrypoint "$base")
image_entrypoint=$(entrypoint "$IMAGE")
[ "$image_entrypoint" = "$base_entrypoint" ] ||
	fail "entrypoint is $image_entrypoint, upstream has $base_entrypoint"
echo "ok: entrypoint is $image_entrypoint, as upstream"

base_user=$(user "$base")
image_user=$(user "$IMAGE")
[ "$image_user" = "$base_user" ] || fail "user is '$image_user', upstream has '$base_user'"
[ -z "$image_user" ] || fail "user is set to '$image_user'"
echo "ok: no user is set, as upstream"

base_layers=$(layers "$base")
image_layers=$(layers "$IMAGE")
[ -n "$base_layers" ] || fail "the upstream image has no layers"
[ "$(echo "$image_layers" | sed '$d')" = "$base_layers" ] ||
	fail "the image is not the upstream image with exactly one layer more"
echo "ok: the upstream layers and exactly one more"

# --help exits 1 by itself.
help=$(docker run --rm "$IMAGE" --help 2>&1 || true)
echo "$help" | grep -q -e '-run-node-service' || fail "--help does not list -run-node-service: $help"
echo "ok: the binary starts and has the flag -run-node-service"

echo "PASS: $IMAGE"

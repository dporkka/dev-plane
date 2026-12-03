set -eu
cd "$1"
suffix="${1##*.}"
vol="dev-plane-proof-$suffix"
ctr="dev-plane-proof-ref-$suffix"
image=470ab4e66a1a915004339e9623d15dc4a727215d5c4e18366be1a4006bb4002b
# Fail closed on collision. Only remove the exact newly created fixture.
if podman volume exists "$vol" || podman container exists "$ctr"; then exit 1; fi
podman volume create --label dev-plane.fixture="$suffix" "$vol"
podman create --pull=never --network none --name "$ctr" --volume "$vol:/fixture" "$image" true >container-id
if podman volume rm "$vol" >referenced.log 2>&1; then echo 'FAIL: referenced volume removed'; exit 1; fi
podman volume exists "$vol"
echo 'PASS referenced volume preserved'
podman rm "$ctr"
podman volume rm "$vol"
if podman volume exists "$vol"; then echo 'FAIL: volume survived'; exit 1; fi
echo 'PASS non-force fixture removal'
echo 'PASS unique fixture identity'
sha256sum referenced.log container-id

#!/usr/bin/env bash
set -euo pipefail

version=${1:?usage: build-release-asset.sh VERSION GOOS GOARCH}
goos=${2:?missing GOOS}
goarch=${3:?missing GOARCH}
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "expected a numeric version such as 0.1.1" >&2
  exit 1
fi

case "$goos/$goarch" in
  linux/amd64) library=cpa-quota-history.so; cpa_arch=amd64 ;;
  linux/arm64) library=cpa-quota-history.so; cpa_arch=aarch64 ;;
  darwin/arm64) library=cpa-quota-history.dylib; cpa_arch=aarch64 ;;
  *) echo "unsupported release target: $goos/$goarch" >&2; exit 1 ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
work=$(cd "$work" && pwd -P)
asset="cpa-quota-history_${version}_${goos}_${goarch}.zip"

cpa_version=8.1.11
cpa_archive="CLIProxyAPI_${cpa_version}_${goos}_${cpa_arch}.tar.gz"
cpa_url="https://github.com/router-for-me/CLIProxyAPI/releases/download/v${cpa_version}"
curl --fail --silent --show-error --location --retry 3 "$cpa_url/$cpa_archive" -o "$work/$cpa_archive"
curl --fail --silent --show-error --location --retry 3 "$cpa_url/checksums.txt" -o "$work/checksums.txt"
(
  cd "$work"
  awk -v asset="$cpa_archive" '$2 == asset {print}' checksums.txt > cpa-checksum.txt
  test -s cpa-checksum.txt
  shasum -a 256 -c cpa-checksum.txt
  tar -xzf "$cpa_archive" cli-proxy-api
)

cd "$root"
if [[ "$goos" == linux ]]; then
  docker run --rm --platform "linux/$goarch" \
    --mount "type=bind,src=$root,dst=/src,readonly" \
    --mount "type=bind,src=$work,dst=/work" \
    --workdir /src --env "PLUGIN_VERSION=$version" golang:1.26-bookworm bash -euo pipefail -c '
      export CGO_ENABLED=1
      go test -buildvcs=false ./...
      go build -buildvcs=false -trimpath -buildmode=c-shared \
        -ldflags="-s -w -X main.pluginVersion=$PLUGIN_VERSION" -o /work/cpa-quota-history.so .
      glibc=$(readelf --version-info /work/cpa-quota-history.so |
        grep -oE "GLIBC_[0-9]+(\.[0-9]+)+" | sed "s/^GLIBC_//" | sort -Vu | tail -1)
      test -n "$glibc"
      echo "Required glibc version: $glibc"
      dpkg --compare-versions "$glibc" le 2.34
    '
  docker run --rm --platform "linux/$goarch" --network none \
    --mount "type=bind,src=$root,dst=/src,readonly" \
    --mount "type=bind,src=$work,dst=/work,readonly" almalinux:9 \
    bash /src/smoke.sh /work/cli-proxy-api "/work/$library"
else
  if [[ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" != "$goos/$goarch" ]]; then
    echo "building darwin/arm64 requires a native Apple Silicon Go toolchain" >&2
    exit 1
  fi
  export CGO_ENABLED=1
  go test -buildvcs=false ./...
  go build -buildvcs=false -trimpath -buildmode=c-shared \
    -ldflags="-s -w -X main.pluginVersion=$version" -o "$work/$library" .
  bash ./smoke.sh "$work/cli-proxy-api" "$work/$library"
fi

(
  cd "$work"
  zip -X -q "$asset" "$library"
  test "$(unzip -Z -1 "$asset")" = "$library"
)
mkdir -p release-assets
mv "$work/$asset" "release-assets/$asset"

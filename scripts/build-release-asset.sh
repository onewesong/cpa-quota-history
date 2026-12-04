#!/usr/bin/env bash
set -euo pipefail

version=${1:?usage: build-release-asset.sh VERSION GOOS GOARCH}
goos=${2:?missing GOOS}
goarch=${3:?missing GOARCH}
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "expected a numeric version such as 0.1.1" >&2
  exit 1
fi

case "$goarch" in
  amd64) cpa_arch=amd64 ;;
  arm64) cpa_arch=aarch64 ;;
  *) echo "unsupported release architecture: $goarch" >&2; exit 1 ;;
esac
case "$goos" in
  linux) library=cpa-quota-history.so; archive_ext=tar.gz; cpa_binary=cli-proxy-api ;;
  darwin) library=cpa-quota-history.dylib; archive_ext=tar.gz; cpa_binary=cli-proxy-api ;;
  windows) library=cpa-quota-history.dll; archive_ext=zip; cpa_binary=cli-proxy-api.exe ;;
  *) echo "unsupported release OS: $goos" >&2; exit 1 ;;
esac

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
work=$(cd "$work" && pwd -P)
if [[ "$goos" == windows ]]; then
  work=$(cygpath -m "$work")
fi
python=${PYTHON:-python3}
asset="cpa-quota-history_${version}_${goos}_${goarch}.zip"

cpa_version=8.1.11
cpa_archive="CLIProxyAPI_${cpa_version}_${goos}_${cpa_arch}.$archive_ext"
cpa_url="https://github.com/router-for-me/CLIProxyAPI/releases/download/v${cpa_version}"
curl --fail --silent --show-error --location --retry 3 "$cpa_url/$cpa_archive" -o "$work/$cpa_archive"
curl --fail --silent --show-error --location --retry 3 "$cpa_url/checksums.txt" -o "$work/checksums.txt"
(
  cd "$work"
  "$python" - "$cpa_archive" "$cpa_binary" <<'PY'
import hashlib
from pathlib import Path, PurePosixPath
import sys
import tarfile
import zipfile

archive, binary = sys.argv[1:]
checksums = dict((name.lstrip("*"), digest) for digest, name in (
    line.split(maxsplit=1) for line in Path("checksums.txt").read_text().splitlines() if line
))
with open(archive, "rb") as f:
    actual = hashlib.file_digest(f, "sha256").hexdigest()
if checksums.get(archive) != actual:
    raise SystemExit(f"{archive}: checksum mismatch or missing")
if archive.endswith(".zip"):
    with zipfile.ZipFile(archive) as z:
        member, = [n for n in z.namelist() if PurePosixPath(n).name == binary]
        Path(binary).write_bytes(z.read(member))
else:
    with tarfile.open(archive, "r:gz") as t:
        member, = [m for m in t if m.isfile() and PurePosixPath(m.name).name == binary]
        with t.extractfile(member) as f:
            Path(binary).write_bytes(f.read())
    Path(binary).chmod(0o755)
print(f"{archive}: OK")
PY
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
    python3 /src/scripts/smoke.py "/work/$cpa_binary" "/work/$library"
else
  if [[ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" != "$goos/$goarch" ]]; then
    echo "building $goos/$goarch requires a native Go toolchain" >&2
    exit 1
  fi
  export CGO_ENABLED=1
  go test -buildvcs=false ./...
  go build -buildvcs=false -trimpath -buildmode=c-shared \
    -ldflags="-s -w -X main.pluginVersion=$version" -o "$work/$library" .
  "$python" scripts/smoke.py "$work/$cpa_binary" "$work/$library"
fi

(
  cd "$work"
  "$python" - "$asset" "$library" <<'PY'
import sys
import zipfile

archive, library = sys.argv[1:]
with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
    z.write(library, arcname=library)
with zipfile.ZipFile(archive) as z:
    assert z.namelist() == [library] and z.testzip() is None
PY
)
mkdir -p release-assets
mv "$work/$asset" "release-assets/$asset"

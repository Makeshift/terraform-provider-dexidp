#!/usr/bin/env bash
# Writes a static Terraform provider registry (https://opentofu.org/docs/internals/provider-registry-protocol/)
# for this repository's GitHub releases into <output-dir>. Only releases whose SHA256SUMS signature verifies
# against the signing key are listed, so releases signed with a retired key drop out instead of failing installs.
#
# Usage: build-registry.sh <output-dir> <public-key.asc>
# Env:   GH_REPO        owner/repo whose releases to list (required)
#        NAMESPACE      registry namespace (default: lower-cased repo owner)
#        PROVIDER_TYPE  registry provider type (default: repo name minus "terraform-provider-")
set -euo pipefail

out=${1:?output directory}
key_file=${2:?public key file}
: "${GH_REPO:?set GH_REPO to owner/repo}"
namespace=${NAMESPACE:-$(echo "${GH_REPO%%/*}" | tr '[:upper:]' '[:lower:]')}
repo_name=${GH_REPO##*/}
type=${PROVIDER_TYPE:-${repo_name#terraform-provider-}}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GNUPGHOME="$work/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --batch --quiet --import "$key_file"
key_id=$(gpg --batch --with-colons --list-keys | awk -F: '$1 == "pub" { print $5; exit }')
armor=$(gpg --batch --armor --export "$key_id")

base="$out/v1/providers/$namespace/$type"
rm -rf "$base"
mkdir -p "$base"
versions='[]'

for tag in $(gh release list --exclude-drafts --exclude-pre-releases --limit 1000 --json tagName --jq '.[].tagName'); do
  version=${tag#v}
  prefix="${repo_name}_${version}"
  dir="$work/$tag"
  mkdir -p "$dir"
  if ! gh release download "$tag" --dir "$dir" --pattern "${prefix}_SHA256SUMS" --pattern "${prefix}_SHA256SUMS.sig" --pattern "${prefix}_manifest.json" 2>/dev/null \
    || [[ ! -f "$dir/${prefix}_SHA256SUMS.sig" ]]; then
    echo "skip $tag: no signed checksums" >&2
    continue
  fi
  if ! gpg --batch --quiet --verify "$dir/${prefix}_SHA256SUMS.sig" "$dir/${prefix}_SHA256SUMS" 2>/dev/null; then
    echo "skip $tag: not signed by $key_id" >&2
    continue
  fi

  protocols=$(jq -c '.metadata.protocol_versions // ["5.0"]' "$dir/${prefix}_manifest.json" 2>/dev/null || echo '["5.0"]')
  download="https://github.com/$GH_REPO/releases/download/$tag"
  platforms='[]'
  while read -r shasum filename; do
    [[ $filename =~ ^${prefix}_([a-z0-9]+)_([a-z0-9]+)\.zip$ ]] || continue
    os=${BASH_REMATCH[1]}
    arch=${BASH_REMATCH[2]}
    mkdir -p "$base/$version/download/$os"
    jq -n \
      --argjson protocols "$protocols" --arg os "$os" --arg arch "$arch" --arg filename "$filename" \
      --arg download_url "$download/$filename" --arg shasums_url "$download/${prefix}_SHA256SUMS" \
      --arg shasums_signature_url "$download/${prefix}_SHA256SUMS.sig" --arg shasum "$shasum" \
      --arg key_id "$key_id" --arg ascii_armor "$armor" \
      '{protocols: $protocols, os: $os, arch: $arch, filename: $filename, download_url: $download_url,
        shasums_url: $shasums_url, shasums_signature_url: $shasums_signature_url, shasum: $shasum,
        signing_keys: {gpg_public_keys: [{key_id: $key_id, ascii_armor: $ascii_armor}]}}' \
      > "$base/$version/download/$os/$arch"
    platforms=$(jq -c --arg os "$os" --arg arch "$arch" '. + [{os: $os, arch: $arch}]' <<<"$platforms")
  done < "$dir/${prefix}_SHA256SUMS"

  versions=$(jq -c --arg version "$version" --argjson protocols "$protocols" --argjson platforms "$platforms" \
    '. + [{version: $version, protocols: $protocols, platforms: $platforms}]' <<<"$versions")
  echo "listed $tag ($(jq length <<<"$platforms") platforms)" >&2
done

[[ $(jq length <<<"$versions") -gt 0 ]] || { echo "no release is signed by $key_id" >&2; exit 1; }
jq -n --argjson versions "$versions" '{versions: $versions}' > "$base/versions"
touch "$out/.nojekyll"

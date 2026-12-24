#!/usr/bin/env bash
set -euo pipefail

tag=${RELEASE_TAG:?}
repo=${GITHUB_REPOSITORY:?}
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 1
version=${tag#v}
assets=("dist/WallLive-$version-Setup-x64.exe" "dist/walllive-$version-amd64.deb"
        "dist/walllive-$version-amd64.rpm" dist/SHA256SUMS)
for file in "${assets[@]}"; do
  [[ -s "$file" ]] || { echo "Missing file: $file" >&2; exit 1; }
done
(cd dist && sha256sum -c SHA256SUMS)

# On main, never attach a new commit's binaries to an older version.
if [[ "$GITHUB_REF" == refs/heads/main ]]; then
  refs=$(gh api "repos/$repo/git/matching-refs/tags/$tag" --jq '.[].ref')
  if grep -Fxq "refs/tags/$tag" <<<"$refs"; then
    commit=$(gh api "repos/$repo/commits/$tag" --jq '.sha')
    if [[ "$commit" != "$GITHUB_SHA" ]]; then
      echo "$tag already belongs to $commit. Bump VERSION for a new release."
      exit 0
    fi
  fi
elif [[ "$GITHUB_REF" != "refs/tags/$tag" ]]; then
  echo "Unexpected ref: $GITHUB_REF" >&2
  exit 1
fi

if names=$(gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name'); then
  # A release created in the GitHub UI may already exist without installers.
  missing=()
  for file in "${assets[@]}"; do
    if ! grep -Fxq "${file##*/}" <<<"$names"; then
      missing+=("$file")
    fi
  done
  if (( ${#missing[@]} == 0 )); then
    echo "$tag is already complete."
  elif (( ${#missing[@]} == ${#assets[@]} )); then
    gh release upload "$tag" "${assets[@]}" --repo "$repo"
  else
    echo "Partial release. Refusing to mix installers and checksums from different builds." >&2
    exit 1
  fi
else
  gh release create "$tag" "${assets[@]}" --repo "$repo" --target "$GITHUB_SHA" --generate-notes
fi

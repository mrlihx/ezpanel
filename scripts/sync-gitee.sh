#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  source|catalog) [[ $# -eq 1 ]] || exit 2 ;;
  release) [[ $# -eq 3 && -d $3 ]] || { echo '用法：sync-gitee.sh release <tag> <dir>' >&2; exit 2; } ;;
  *) echo '用法：sync-gitee.sh source|catalog|release <tag> <dir>' >&2; exit 2 ;;
esac
: "${GITEE_TOKEN:?缺少 GITEE_TOKEN}"
repo=https://gitee.com/mrlihx/ezpanel.git
api=https://gitee.com/api/v5/repos/mrlihx/ezpanel/releases
export GIT_CONFIG_COUNT=1
export GIT_CONFIG_KEY_0=http.https://gitee.com/.extraheader
export GIT_CONFIG_VALUE_0="Authorization: Basic $(printf '%s' "mrlihx:$GITEE_TOKEN" | base64 | tr -d '\r\n')"

gitee_get() {
  curl -fsS --max-time 20 --header "Authorization: Bearer $GITEE_TOKEN" "$1"
}

case "$1" in
  source)
    git push "$repo" HEAD:refs/heads/main
    ;;
  catalog)
    git push "$repo" HEAD:refs/heads/catalog-data
    ;;
  release)
    tag=$2
    dir=$3
    git push "$repo" "refs/tags/$tag:refs/tags/$tag"
    id=$(gitee_get "$api/tags/$tag" | jq -r '.id // empty') || id=
    if [[ -z $id ]]; then
      prerelease=false
      if [[ $tag == v0.* ]]; then prerelease=true; fi
      title="EzPanel ${tag#v}"
      if [[ $tag == *-r* ]]; then
        version=${tag%%-r*}
        title="EzPanel ${version#v}（发布修订 ${tag##*-r}）"
      fi
      id=$(curl -fsS --max-time 30 \
        --data-urlencode "access_token=$GITEE_TOKEN" \
        --data-urlencode "tag_name=$tag" \
        --data-urlencode "target_commitish=$(git rev-list -n 1 "$tag")" \
        --data-urlencode "name=$title" \
        --data-urlencode "body=同版本发行说明：https://github.com/mrlihx/ezpanel/releases/tag/$tag" \
        --data-urlencode "prerelease=$prerelease" "$api" | jq -er '.id')
    fi
    assets=$(gitee_get "$api/$id/attach_files")
    files=()
    for file in "$dir"/*; do
      case ${file##*/} in SHA256SUMS|SHA256SUMS.sig) continue ;; esac
      files+=("$file")
    done
    # 签名文件最后上传，避免将附件尚未齐全的版本当成可用更新。
    files+=("$dir/SHA256SUMS" "$dir/SHA256SUMS.sig")
    for file in "${files[@]}"; do
      name=$(basename "$file")
      if jq -e --arg name "$name" '.[] | select(.name == $name)' <<<"$assets" >/dev/null; then
        curl -fsSL --max-time 120 "https://gitee.com/mrlihx/ezpanel/releases/download/$tag/$name" | cmp -s "$file" - ||
          { echo "Gitee 已有同名附件且内容不同：$name" >&2; exit 1; }
        continue
      fi
      echo "正在同步附件：$name"
      curl -fsS --max-time 900 --form-string "access_token=$GITEE_TOKEN" \
        --form "file=@$file" "$api/$id/attach_files" >/dev/null
    done
    assets=$(gitee_get "$api/$id/attach_files")
    for file in "${files[@]}"; do
      name=${file##*/}
      size=$(wc -c < "$file")
      jq -e --arg name "$name" --argjson size "$((size))" \
        'any(.[]; .name == $name and .size == $size)' <<< "$assets" >/dev/null ||
        { echo "Gitee 发行附件缺失或大小不匹配：$name" >&2; exit 1; }
    done
    ;;
  *) echo "未知同步操作" >&2; exit 1 ;;
esac

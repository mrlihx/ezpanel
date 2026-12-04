#!/bin/bash
set -eu
umask 077

bin=$1
install_dir=$2
work=$3
err_file=$install_dir/data/panel-update-error.txt
unit=ezpanel.service
snapshot=
next=
stopped=false
switched=false

wait_ready() {
  for _ in {1..25}; do
    if systemctl is-active --quiet "$unit" && "$bin" ready --install-dir "$install_dir" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  return 1
}

restore_snapshot() {
  systemctl stop "$unit" || return 1
  cp -a -- "$snapshot/ezpanel" "$next" || return 1
  mkdir -- "$snapshot/failed" || return 1
  mv -- "$snapshot/.complete" "$snapshot/.restored" || return 1
  local name
  for name in data plugins; do
    if [[ -e $install_dir/$name ]]; then
      mv -- "$install_dir/$name" "$snapshot/failed/$name" || return 1
    fi
    if [[ -e $snapshot/$name ]]; then
      mv -- "$snapshot/$name" "$install_dir/$name" || return 1
    fi
  done
  mv -f -- "$next" "$bin" || return 1
  systemctl start "$unit" && wait_ready
}

finish() {
  local result=$? reason
  trap - EXIT
  if (( result != 0 )); then
    if [[ $switched == true ]]; then
      # 恢复程序和私有数据，失败版本的数据保留在快照目录下。
      if restore_snapshot; then
        reason="新版本启动失败，已恢复旧程序和面板数据。"
      else
        reason="自动回滚未完成，请检查服务日志和快照。"
      fi
    elif [[ $stopped == true ]]; then
      reason="升级前备份或程序替换失败。"
      systemctl start "$unit" && wait_ready && reason="升级前备份或程序替换失败，旧服务已恢复。"
    else
      reason="升级已中止，请检查是否有活动任务或查看服务日志。"
    fi
    printf '%s 快照：%s\n' "$reason" "${snapshot:-无}" >&2
    if [[ -d $install_dir/data ]]; then
      printf '%s\n' "$reason" > "$err_file"
    fi
  fi
  if [[ -n $next ]]; then rm -f -- "$next"; fi
  rm -rf -- "$work"
  exit "$result"
}
trap finish EXIT

"$bin" upgrade-check --install-dir "$install_dir"
next=$(mktemp -- "$bin.update.XXXXXXXX")
install -m 0755 -- "$work/ezpanel.new" "$next"
stopped=true
systemctl stop "$unit"

# 与命令行安装器使用同一快照格式，成功升级后也能手动回滚。
install -d -m 0700 -- "$install_dir/.snapshots"
snapshot=$(mktemp -d -- "$install_dir/.snapshots/online-XXXXXXXX")
cp -a -- "$bin" "$snapshot/ezpanel"
touch "$snapshot/binary.present"
cp -a -- "$(systemctl show --property=FragmentPath --value "$unit")" "$snapshot/$unit"
touch "$snapshot/unit.present"
cp -a --reflink=auto -- "$install_dir/data" "$snapshot/data"
if [[ -e $install_dir/plugins ]]; then
  cp -a --reflink=auto -- "$install_dir/plugins" "$snapshot/plugins"
fi
printf 'ezpanel-snapshot-v1\n' > "$snapshot/.complete"

mv -f -- "$next" "$bin"
switched=true
systemctl start "$unit"
wait_ready

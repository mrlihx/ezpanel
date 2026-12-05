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


# 只轮换已完成的生产升级快照。失败现场和其他用途的备份单独保留。
prune_upgrade_snapshots() {
  local root=$1 current=$2 path name stamp kept=1
  local -a diagnostics
  while IFS= read -r path; do
    name=${path##*/}
    [[ $path != "$current" && ! -L $path && -f $path/.complete ]] || continue
    [[ $name =~ ^online-[[:alnum:]]{8}$ || $name =~ ^[0-9]{8}T[0-9]{6}Z-[0-9]+$ ]] || continue
    if (( kept < 3 )); then
      kept=$((kept + 1))
    else
      rm -rf -- "$path" || return 1
    fi
  done < <(
    for path in "$root"/*; do
      [[ ! -L $path && ! -L $path/.complete && -f $path/.complete && -d $path/data ]] || continue
      # 回滚时保存的故障现场需要单独检查和清理。
      diagnostics=("$path"/failed-*)
      [[ -e ${diagnostics[0]:-} ]] && continue
      stamp=$(find "$path/.complete" -maxdepth 0 -printf '%T@') || continue
      printf '%s %s\n' "$stamp" "$path"
    done | LC_ALL=C sort -k1,1nr -k2r | cut -d ' ' -f2-
  )
}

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
        reason="新版本启动失败，已恢复旧程序和面板数据。"; reason_code="update.restored"
      else
        reason="自动回滚未完成，请检查服务日志和快照。"; reason_code="update.rollback_incomplete"
      fi
    elif [[ $stopped == true ]]; then
      reason="升级前备份或程序替换失败。"; reason_code="update.backup_failed"
      systemctl start "$unit" && wait_ready && { reason="升级前备份或程序替换失败，旧服务已恢复。"; reason_code="update.backup_failed_restored"; }
    else
      reason="升级已中止，请检查是否有活动任务或查看服务日志。"; reason_code="update.aborted"
    fi
    printf '%s 快照：%s\n' "$reason" "${snapshot:-无}" >&2
    if [[ -d $install_dir/data ]]; then
      printf '%s\n' "$reason_code" > "$err_file"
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
prune_upgrade_snapshots "$install_dir/.snapshots" "$snapshot" || printf '%s\n' update.snapshot_prune_failed >&2

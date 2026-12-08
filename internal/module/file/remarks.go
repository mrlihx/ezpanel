package file

// 只匹配标准目录本身，不覆盖其子目录的自定义备注。
var builtinRemarks = map[string]string{
	"/":           "file.remark.root_directory",
	"/bin":        "file.remark.bin",
	"/boot":       "file.remark.boot",
	"/dev":        "file.remark.dev",
	"/etc":        "file.remark.etc",
	"/home":       "file.remark.home",
	"/lib":        "file.remark.lib",
	"/lib64":      "file.remark.lib64",
	"/lost+found": "file.remark.lost_found",
	"/media":      "file.remark.media",
	"/mnt":        "file.remark.mnt",
	"/opt":        "file.remark.opt",
	"/proc":       "file.remark.proc",
	"/root":       "file.remark.root",
	"/run":        "file.remark.run",
	"/sbin":       "file.remark.sbin",
	"/srv":        "file.remark.srv",
	"/sys":        "file.remark.sys",
	"/tmp":        "file.remark.tmp",
	"/usr":        "file.remark.usr",
	"/usr/bin":    "file.remark.usr_bin",
	"/usr/lib":    "file.remark.usr_lib",
	"/usr/local":  "file.remark.usr_local",
	"/usr/sbin":   "file.remark.usr_sbin",
	"/usr/share":  "file.remark.usr_share",
	"/var":        "file.remark.var",
	"/var/cache":  "file.remark.var_cache",
	"/var/lib":    "file.remark.var_lib",
	"/var/log":    "file.remark.var_log",
	"/var/spool":  "file.remark.var_spool",
	"/var/tmp":    "file.remark.var_tmp",
}

// Syncthing 在同步目录内自动生成或维护的标记与版本文件/目录默认备注（未手动覆盖时生效）。
var syncthingMarkerRemarks = map[string]string{
	".stfolder":       "file.remark.syncthing_marker",
	".stignore":       "file.remark.syncthing_marker",
	".stversions":     "file.remark.syncthing_marker",
	".stglobalignore": "file.remark.syncthing_marker",
}

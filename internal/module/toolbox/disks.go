package toolbox

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"ezpanel/internal/executor"
	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/response"
	"github.com/gin-gonic/gin"
	"golang.org/x/sys/unix"
)

type blockDevice struct {
	Path        string        `json:"path"`
	Type        string        `json:"type"`
	FSType      string        `json:"fstype"`
	Size        uint64        `json:"size"`
	Used        *uint64       `json:"used,omitempty"`
	Model       string        `json:"model"`
	UUID        string        `json:"uuid"`
	Mountpoints []string      `json:"mountpoints"`
	Children    []blockDevice `json:"children,omitempty"`
	System      bool          `json:"system"`
	Mountable   bool          `json:"mountable"`
}

func (m *Module) diskInventory(ctx context.Context) ([]blockDevice, error) {
	out, err := command(ctx, "lsblk", "--json", "--bytes", "--exclude", "7,11", "--output", "NAME,PATH,TYPE,FSTYPE,SIZE,MODEL,UUID,MOUNTPOINTS")
	if err != nil {
		return nil, err
	}
	var tree struct {
		Devices []blockDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal([]byte(out), &tree); err != nil {
		return nil, err
	}
	var system func(blockDevice) bool
	system = func(d blockDevice) bool {
		for _, target := range d.Mountpoints {
			if target == "" {
				continue
			}
			if slices.Contains([]string{"/", "/boot", "/boot/efi", "/efi", "/usr", "/etc", "/var", "/home", "/opt"}, target) ||
				pathsafe.Contains(target, m.installDir) {
				return true
			}
		}
		for _, child := range d.Children {
			if system(child) {
				return true
			}
		}
		return false
	}
	devices := []blockDevice{}
	var appendDevice func(blockDevice, bool, string)
	appendDevice = func(d blockDevice, systemDisk bool, model string) {
		children := d.Children
		d.Children = nil
		d.Model = strings.TrimSpace(d.Model)
		if d.Model == "" {
			d.Model = model
		}
		d.Mountpoints = slices.DeleteFunc(d.Mountpoints, func(value string) bool { return value == "" || value == "[SWAP]" })
		if len(d.Mountpoints) > 0 {
			var st unix.Statfs_t
			if err := unix.Statfs(d.Mountpoints[0], &st); err == nil && st.Blocks >= st.Bfree {
				used := (st.Blocks - st.Bfree) * uint64(st.Bsize)
				d.Used = &used
			}
		}
		d.System = systemDisk
		d.Mountable = !d.System && slices.Contains([]string{"ext2", "ext3", "ext4", "xfs", "btrfs", "vfat", "exfat", "ntfs", "ntfs3", "f2fs"}, d.FSType)
		if i := slices.IndexFunc(devices, func(existing blockDevice) bool { return existing.Path == d.Path }); i >= 0 {
			devices[i].System = devices[i].System || d.System
			devices[i].Mountable = devices[i].Mountable && !d.System
		} else {
			devices = append(devices, d)
		}
		for _, child := range children {
			appendDevice(child, systemDisk, d.Model)
		}
	}
	for _, device := range tree.Devices {
		appendDevice(device, system(device), "")
	}
	return devices, nil
}

func (m *Module) readDisks(c *gin.Context) {
	devices, err := m.diskInventory(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	response.OK(c, gin.H{"list": devices})
}

func (m *Module) changeMount(c *gin.Context) {
	var in struct {
		Action string `json:"action"`
		Device string `json:"device"`
		Target string `json:"target"`
	}
	if !response.Bind(c, &in) {
		return
	}
	ctx := c.Request.Context()
	m.mu.Lock()
	defer m.mu.Unlock()
	devices, err := m.diskInventory(ctx)
	if err != nil {
		fail(c, err)
		return
	}
	idx := slices.IndexFunc(devices, func(d blockDevice) bool { return d.Path == in.Device })
	if idx < 0 {
		response.FailEvent(c, response.NotFound, "api.disk_device_does_not_exist")
		return
	}
	device := devices[idx]
	if device.System {
		response.FailEvent(c, response.Forbidden, "api.system_disk_does_not_support_changing_the")
		return
	}
	switch in.Action {
	case "mount":
		if !device.Mountable || len(device.Mountpoints) > 0 {
			response.FailEvent(c, response.Invalid, "api.please_select_an_unmounted_disk_or_partition")
			return
		}
		if err := m.mountDisk(ctx, device.Path, strings.TrimSpace(in.Target)); err != nil {
			fail(c, err)
			return
		}
	case "unmount":
		if !slices.Contains(device.Mountpoints, in.Target) {
			response.FailEvent(c, response.Invalid, "api.the_mount_point_is_currently_not_mounted")
			return
		}
		if _, err := command(ctx, "umount", "--", in.Target); err != nil {
			fail(c, err)
			return
		}
	default:
		response.FailEvent(c, response.Invalid, "api.please_choose_mount_or_unmount")
		return
	}
	response.OK(c, nil)
}

func (m *Module) mountDisk(ctx context.Context, device, requested string) error {
	policy, err := pathsafe.New(m.installDir)
	if err != nil {
		return err
	}
	target, err := policy.Check(requested, true)
	if err != nil || policy.CheckTree(target) != nil {
		return localize.Error("error.select_a_valid_and_unprotected_mount_directory")
	}
	findmnt, err := executor.LookPath("findmnt")
	if err != nil {
		return err
	}
	result, err := executor.Run(ctx, 5*time.Second, findmnt, "--mountpoint", target, "--noheadings")
	if err == nil {
		return localize.Error("error.selected_directory_is_already_a_mount_point")
	}
	if result.ExitCode != 1 {
		return localize.Error("error.could_not_check_directory_mount_state")
	}
	if err := os.MkdirAll(target, 0755); err != nil {
		return err
	}
	dir, err := os.Open(target)
	if err != nil {
		return err
	}
	_, err = dir.Readdirnames(1)
	dir.Close()
	if err != io.EOF {
		return localize.Error("error.mount_directory_must_be_empty")
	}
	_, err = command(ctx, "mount", "--", device, target)
	return err
}

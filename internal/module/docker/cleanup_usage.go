package docker

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const AnonymousVolumeLabel = "com.docker.volume.anonymous"

type CleanupUsage struct {
	ImageBytes, CacheBytes, ContainerBytes, VolumeBytes int64
	ImageCount, CacheCount, ContainerCount, VolumeCount int
}

func (m *Module) CleanupUsage(ctx context.Context) (CleanupUsage, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var usage struct {
		Images []struct {
			ID                           string
			Size, SharedSize, Containers int64
		}
		BuildCache []struct {
			Size          int64
			InUse, Shared bool
			Type          string
		}
		Containers []struct {
			State  string
			SizeRw int64
		}
		Volumes []struct {
			Driver    string
			Labels    map[string]string
			UsageData *struct{ RefCount, Size int64 }
		}
	}
	if err := m.json(ctx, http.MethodGet, "/system/df", nil, &usage); err != nil {
		return CleanupUsage{}, err
	}
	var result CleanupUsage
	var dangling []struct{ ID string }
	filter := url.QueryEscape(`{"dangling":["true"]}`)
	if err := m.json(ctx, http.MethodGet, "/images/json?filters="+filter, nil, &dangling); err == nil {
		ids := make(map[string]bool, len(dangling))
		for _, image := range dangling {
			ids[image.ID] = true
		}
		for _, image := range usage.Images {
			if ids[image.ID] && image.Containers == 0 {
				result.ImageCount++
				// 共享层可能还被其他镜像引用，只累计独占空间。
				if image.SharedSize >= 0 {
					result.ImageBytes += max(0, image.Size-image.SharedSize)
				}
			}
		}
	}
	for _, cache := range usage.BuildCache {
		if !cache.InUse && !cache.Shared && cache.Type != "internal" && cache.Type != "frontend" {
			result.CacheBytes += max(0, cache.Size)
			result.CacheCount++
		}
	}
	for _, container := range usage.Containers {
		if container.State == "exited" || container.State == "dead" || container.State == "created" {
			result.ContainerBytes += max(0, container.SizeRw)
			result.ContainerCount++
		}
	}
	for _, volume := range usage.Volumes {
		if _, anonymous := volume.Labels[AnonymousVolumeLabel]; anonymous && volume.Driver == "local" &&
			volume.UsageData != nil && volume.UsageData.RefCount == 0 {
			result.VolumeBytes += max(0, volume.UsageData.Size)
			result.VolumeCount++
		}
	}
	return result, nil
}

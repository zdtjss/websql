//go:build !linux

package sysmetrics

// sampleCgroup 非 Linux 平台无 cgroup 采集能力，返回零值。
func sampleCgroup() cgroupSample {
	return cgroupSample{}
}

// inContainer 非 Linux 平台统一按宿主口径采集。
func inContainer() bool {
	return false
}

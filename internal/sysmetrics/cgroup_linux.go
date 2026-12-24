//go:build linux

package sysmetrics

import (
	"os"
	"strings"
)

const (
	procSelfCgroupPath    = "/proc/self/cgroup"
	procSelfMountinfoPath = "/proc/self/mountinfo"

	metricsScopeAuto      = "auto"
	metricsScopeHost      = "host"
	metricsScopeContainer = "container"
)

// sampleCgroup 读取当前进程所属 cgroup（容器自身）的指标；非容器或读取失败时返回零值。
func sampleCgroup() cgroupSample {
	cg, err := os.ReadFile(procSelfCgroupPath)
	if err != nil || len(cg) == 0 {
		return cgroupSample{}
	}
	mi, err := os.ReadFile(procSelfMountinfoPath)
	if err != nil || len(mi) == 0 {
		return cgroupSample{}
	}
	v2Dir, v1Dirs := resolveCgroupDirs(string(cg), string(mi))
	if v2Dir != "" {
		if s := readCgroupV2(v2Dir); s.anyOK() {
			return s
		}
	}
	if len(v1Dirs) > 0 {
		cpuDir := v1Dirs["cpu"]
		if cpuDir == "" {
			cpuDir = v1Dirs["cpuacct"]
		}
		if s := readCgroupV1(cpuDir, v1Dirs["cpuacct"], v1Dirs["memory"], v1Dirs["blkio"], v1Dirs["cpuset"]); s.anyOK() {
			return s
		}
	}
	return cgroupSample{}
}

// inContainer 判断当前进程是否运行在容器内；支持 WEBSQL_METRICS_SCOPE=auto|host|container 覆盖。
func inContainer() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WEBSQL_METRICS_SCOPE"))) {
	case metricsScopeContainer:
		return true
	case metricsScopeHost:
		return false
	}
	if fileExists("/.dockerenv") || fileExists("/run/.containerenv") {
		return true
	}
	if strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_HOST")) != "" {
		return true
	}
	if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		text := string(data)
		for _, marker := range []string{"docker", "kubepods", "containerd", "lxc", "podman", "libpod"} {
			if strings.Contains(text, marker) {
				return true
			}
		}
	}
	return false
}

func fileExists(filePath string) bool {
	_, err := os.Stat(filePath)
	return err == nil
}

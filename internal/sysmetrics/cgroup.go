package sysmetrics

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// cgroupV1UnlimitedMem cgroup v1 未设置内存上限时的 limit_in_bytes 取值接近 2^63，
// 大于 1<<60 一律视为未限制。
const cgroupV1UnlimitedMem = uint64(1) << 60

// cgroupSample 一次容器 cgroup 采样结果；各字段独立降级，读取失败时对应 OK 为 false。
type cgroupSample struct {
	CPUOK           bool
	CPUUsageSeconds float64 // 容器 cgroup 累计 CPU 时间（秒）
	CPULimitCores   float64 // 有效核数：quota/period；无 quota 时为 cpuset 核数或进程可见核数
	CPULimited      bool    // 是否设置了 quota 硬上限
	ThrottledOK     bool
	ThrottledCount  uint64  // 累计被限流次数
	ThrottledMs     float64 // 累计被限流时长（毫秒）
	MemOK           bool
	MemUsedBytes    uint64 // 工作集（不含可回收 page cache）
	MemLimitBytes   uint64 // 内存上限（未限制时为 0）
	MemLimited      bool
	IOOK            bool
	IOReadBytes     uint64
	IOWriteBytes    uint64
}

func (s cgroupSample) anyOK() bool {
	return s.CPUOK || s.MemOK || s.IOOK
}

// readCgroupV2 读取 cgroup v2 目录（容器自身 cgroup）下的指标。
func readCgroupV2(dir string) cgroupSample {
	var s cgroupSample
	if kv, ok := parseKeyValueFile(filepath.Join(dir, "cpu.stat")); ok {
		if v, ok := kv["usage_usec"]; ok {
			s.CPUUsageSeconds = float64(v) / 1e6
			s.CPUOK = true
		}
		if v, ok := kv["nr_throttled"]; ok {
			s.ThrottledCount = v
			s.ThrottledOK = true
		}
		if v, ok := kv["throttled_usec"]; ok {
			s.ThrottledMs = float64(v) / 1e3
			s.ThrottledOK = true
		}
	}
	if quota, period, limited, ok := readCPUMax(filepath.Join(dir, "cpu.max")); ok {
		if limited {
			s.CPULimitCores = quota / period
			s.CPULimited = true
		} else if n := readCpusetCPUCount(filepath.Join(dir, "cpuset.cpus.effective")); n > 0 {
			s.CPULimitCores = float64(n)
		}
	}
	if s.CPULimitCores <= 0 {
		s.CPULimitCores = float64(runtime.NumCPU())
	}

	if cur, err := readUintFile(filepath.Join(dir, "memory.current")); err == nil {
		var inactive uint64
		if kv, ok := parseKeyValueFile(filepath.Join(dir, "memory.stat")); ok {
			inactive = kv["inactive_file"]
		}
		s.MemUsedBytes = subFloor(cur, inactive)
		s.MemOK = true
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "memory.max")); err == nil {
		v := strings.TrimSpace(string(raw))
		if v != "" && v != "max" {
			if limit, err := strconv.ParseUint(v, 10, 64); err == nil && limit > 0 {
				s.MemLimitBytes = limit
				s.MemLimited = true
			}
		}
	}

	if read, write, ok := readCgroupV2IOStat(dir); ok {
		s.IOReadBytes, s.IOWriteBytes, s.IOOK = read, write, true
	}
	return s
}

// readCgroupV1 读取 cgroup v1 各控制器目录下的指标。
func readCgroupV1(cpuDir, cpuacctDir, memDir, blkioDir, cpusetDir string) cgroupSample {
	var s cgroupSample
	if cpuacctDir == "" {
		cpuacctDir = cpuDir
	}
	if cpuacctDir != "" {
		if v, err := readUintFile(filepath.Join(cpuacctDir, "cpuacct.usage")); err == nil {
			s.CPUUsageSeconds = float64(v) / 1e9
			s.CPUOK = true
		}
	}
	if cpuDir != "" {
		quota, errQ := readIntFile(filepath.Join(cpuDir, "cpu.cfs_quota_us"))
		period, errP := readIntFile(filepath.Join(cpuDir, "cpu.cfs_period_us"))
		if errQ == nil && errP == nil && quota > 0 && period > 0 {
			s.CPULimitCores = float64(quota) / float64(period)
			s.CPULimited = true
		}
		if kv, ok := parseKeyValueFile(filepath.Join(cpuDir, "cpu.stat")); ok {
			if v, ok := kv["nr_throttled"]; ok {
				s.ThrottledCount = v
				s.ThrottledOK = true
			}
			if v, ok := kv["throttled_time"]; ok {
				// cgroup v1 throttled_time 单位为纳秒
				s.ThrottledMs = float64(v) / 1e6
				s.ThrottledOK = true
			}
		}
	}
	if s.CPULimitCores <= 0 && cpusetDir != "" {
		if n := readCpusetCPUCountV1(cpusetDir); n > 0 {
			s.CPULimitCores = float64(n)
		}
	}
	if s.CPULimitCores <= 0 {
		s.CPULimitCores = float64(runtime.NumCPU())
	}

	if memDir != "" {
		if cur, err := readUintFile(filepath.Join(memDir, "memory.usage_in_bytes")); err == nil {
			var inactive uint64
			if kv, ok := parseKeyValueFile(filepath.Join(memDir, "memory.stat")); ok {
				inactive = kv["total_inactive_file"]
			}
			s.MemUsedBytes = subFloor(cur, inactive)
			s.MemOK = true
		}
		if limit, err := readUintFile(filepath.Join(memDir, "memory.limit_in_bytes")); err == nil &&
			limit > 0 && limit < cgroupV1UnlimitedMem {
			s.MemLimitBytes = limit
			s.MemLimited = true
		}
	}

	if blkioDir != "" {
		for _, name := range []string{"blkio.throttle.io_service_bytes", "blkio.io_service_bytes"} {
			data, err := os.ReadFile(filepath.Join(blkioDir, name))
			if err != nil || len(data) == 0 {
				continue
			}
			if read, write, ok := parseBlkioServiceBytes(data); ok {
				s.IOReadBytes, s.IOWriteBytes, s.IOOK = read, write, true
				break
			}
		}
	}
	return s
}

func subFloor(a, b uint64) uint64 {
	if b >= a {
		return 0
	}
	return a - b
}

func readUintFile(filePath string) (uint64, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

func readIntFile(filePath string) (int64, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
}

// parseKeyValueFile 解析形如 "key value" 每行一条的统计文件（cpu.stat / memory.stat）。
func parseKeyValueFile(filePath string) (map[string]uint64, bool) {
	data, err := os.ReadFile(filePath)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	out := make(map[string]uint64)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		out[fields[0]] = v
	}
	return out, len(out) > 0
}

// readCPUMax 解析 cgroup v2 cpu.max：格式为 "<quota> <period>" 或 "max <period>"。
func readCPUMax(filePath string) (quota, period float64, limited bool, ok bool) {
	data, err := os.ReadFile(filePath)
	if err != nil || len(data) == 0 {
		return 0, 0, false, false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0, 0, false, false
	}
	p, err := strconv.ParseFloat(fields[1], 64)
	if err != nil || p <= 0 {
		return 0, 0, false, false
	}
	if fields[0] == "max" {
		return 0, p, false, true
	}
	q, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || q <= 0 {
		return 0, 0, false, false
	}
	return q, p, true, true
}

// readCpusetCPUCount 读取 cgroup v2 cpuset.cpus.effective 的核数。
func readCpusetCPUCount(filePath string) int {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return 0
	}
	return parseCpusetCPUCount(string(data))
}

// readCpusetCPUCountV1 读取 cgroup v1 cpuset 控制器目录下的可用核数。
func readCpusetCPUCountV1(dir string) int {
	for _, name := range []string{"cpuset.effective_cpus", "cpuset.cpus"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if n := parseCpusetCPUCount(string(data)); n > 0 {
			return n
		}
	}
	return 0
}

// parseCpusetCPUCount 解析 cpuset 列表（如 "0-3,6-7"）包含的 CPU 核数。
func parseCpusetCPUCount(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	count := 0
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if lo, hi, found := strings.Cut(part, "-"); found {
			l, err1 := strconv.Atoi(strings.TrimSpace(lo))
			h, err2 := strconv.Atoi(strings.TrimSpace(hi))
			if err1 != nil || err2 != nil || h < l {
				continue
			}
			count += h - l + 1
			continue
		}
		if _, err := strconv.Atoi(part); err == nil {
			count++
		}
	}
	return count
}

// parseBlkioServiceBytes 解析 cgroup v1 blkio 统计，每行形如 "8:0 Read 12345"。
func parseBlkioServiceBytes(data []byte) (read, write uint64, ok bool) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		v, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			continue
		}
		switch fields[1] {
		case "Read":
			read += v
			ok = true
		case "Write":
			write += v
			ok = true
		}
	}
	return read, write, ok
}

// readCgroupV2IOStat 读取指定 cgroup v2 目录下的 io.stat。
func readCgroupV2IOStat(dir string) (uint64, uint64, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "io.stat"))
	if err != nil || len(data) == 0 {
		return 0, 0, false
	}
	return parseCgroupV2IOStat(data)
}

// parseCgroupV2IOStat 解析 cgroup v2 io.stat：每行形如 "8:0 rbytes=123 wbytes=456 rios=... wios=..."。
func parseCgroupV2IOStat(data []byte) (uint64, uint64, bool) {
	var read, write uint64
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, f := range fields[1:] {
			kv := strings.SplitN(f, "=", 2)
			if len(kv) != 2 {
				continue
			}
			v, err := strconv.ParseUint(kv[1], 10, 64)
			if err != nil {
				continue
			}
			switch kv[0] {
			case "rbytes":
				read += v
				found = true
			case "wbytes":
				write += v
				found = true
			}
		}
	}
	return read, write, found
}

// resolveCgroupDirs 根据 /proc/self/cgroup 与 /proc/self/mountinfo 内容解析自身 cgroup 目录。
// 兼容 cgroup v2 私有 cgroupns（挂载点即容器自身 cgroup）、v2 host cgroupns（挂载点 + 自身路径）
// 与 cgroup v1 多控制器分别挂载的场景。
func resolveCgroupDirs(cgroupContent, mountinfoContent string) (v2Dir string, v1Dirs map[string]string) {
	v2Path, hasV2, v1Paths := parseCgroupPaths(cgroupContent)
	mounts := parseCgroupMountinfo(mountinfoContent)
	v1Dirs = make(map[string]string)

	if hasV2 {
		for _, m := range mounts {
			if m.fstype == "cgroup2" {
				v2Dir = joinCgroupPath(m.mountPoint, m.root, v2Path)
				break
			}
		}
	}

	if len(v1Paths) > 0 {
		controllers := []string{"cpu", "cpuacct", "memory", "blkio", "cpuset"}
		for _, m := range mounts {
			if m.fstype != "cgroup" {
				continue
			}
			opts := strings.Split(m.superOptions, ",")
			for _, ctrl := range controllers {
				if _, exists := v1Dirs[ctrl]; exists {
					continue
				}
				if !containsString(opts, ctrl) {
					continue
				}
				cgPath, ok := v1Paths[ctrl]
				if !ok {
					continue
				}
				v1Dirs[ctrl] = joinCgroupPath(m.mountPoint, m.root, cgPath)
			}
		}
	}
	return v2Dir, v1Dirs
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

// parseCgroupPaths 解析 /proc/self/cgroup：v2 行形如 "0::/path"，v1 行形如 "3:cpu,cpuacct:/path"。
func parseCgroupPaths(content string) (v2Path string, hasV2 bool, v1Paths map[string]string) {
	v1Paths = make(map[string]string)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		controllers, cgPath := parts[1], parts[2]
		if controllers == "" {
			v2Path, hasV2 = cgPath, true
			continue
		}
		for _, ctrl := range strings.Split(controllers, ",") {
			ctrl = strings.TrimSpace(ctrl)
			if ctrl != "" {
				v1Paths[ctrl] = cgPath
			}
		}
	}
	return v2Path, hasV2, v1Paths
}

type cgroupMountInfo struct {
	root         string
	mountPoint   string
	fstype       string
	superOptions string
}

// parseCgroupMountinfo 解析 /proc/self/mountinfo 中的 cgroup / cgroup2 挂载项。
// 行格式：id parent major:minor root mountPoint mountOptions ... - fstype source superOptions
func parseCgroupMountinfo(content string) []cgroupMountInfo {
	var out []cgroupMountInfo
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		sep := -1
		for i := 6; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+3 >= len(fields) {
			continue
		}
		fstype := fields[sep+1]
		if fstype != "cgroup" && fstype != "cgroup2" {
			continue
		}
		out = append(out, cgroupMountInfo{
			root:         unescapeMountPath(fields[3]),
			mountPoint:   unescapeMountPath(fields[4]),
			fstype:       fstype,
			superOptions: fields[sep+3],
		})
	}
	return out
}

// unescapeMountPath 还原 mountinfo 路径中的八进制转义（空格、制表符等）。
func unescapeMountPath(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	r := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return r.Replace(s)
}

// joinCgroupPath 将挂载点与自身 cgroup 路径拼接；mountRoot 非 "/" 时先去掉挂载根前缀。
func joinCgroupPath(mountPoint, mountRoot, cgPath string) string {
	rel := cgPath
	if mountRoot != "" && mountRoot != "/" && strings.HasPrefix(cgPath, mountRoot) {
		rel = strings.TrimPrefix(cgPath, mountRoot)
	}
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return mountPoint
	}
	return path.Join(mountPoint, rel)
}

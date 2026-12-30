// 尽力读取本机电池状态，供环境块渲染“还剩多少电”。
// 没有电池的台式机/服务器返回 nil 且不报错；结果短暂缓存，
// 避免每次重建环境块都拉起子进程。
//
// 来源：core/util/battery.ts
package util

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BatteryState 是电池充电状态。
type BatteryState string

const (
	BatteryCharging    BatteryState = "charging"
	BatteryDischarging BatteryState = "discharging"
	BatteryFull        BatteryState = "full"
	BatteryIdle        BatteryState = "idle"
	BatteryUnknown     BatteryState = "unknown"
)

// BatteryStatus 是电池百分比与状态。
type BatteryStatus struct {
	Percent int
	State   BatteryState
}

const (
	probeCacheMS   = 30_000
	probeTimeoutMS = 2_000
)

var (
	batteryCacheMu sync.Mutex
	batteryCached  *struct {
		at    time.Time
		value *BatteryStatus
	}
)

func clampPercent(value float64) int {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	rounded := int(math.Round(value))
	if rounded < 0 {
		return 0
	}
	if rounded > 100 {
		return 100
	}
	return rounded
}

func mapLinuxStatus(raw string) BatteryState {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "charging":
		return BatteryCharging
	case "discharging":
		return BatteryDischarging
	case "full":
		return BatteryFull
	case "not charging":
		return BatteryIdle
	default:
		return BatteryUnknown
	}
}

// ReadLinuxBattery 从 /sys/class/power_supply 聚合电池信息。
func ReadLinuxBattery(root string) *BatteryStatus {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	totalCapacity := 0.0
	counted := 0
	state := BatteryUnknown
	stateKnown := false
	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		kindBytes, err := os.ReadFile(filepath.Join(dir, "type"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(kindBytes)) != "Battery" {
			continue
		}
		capacityBytes, err := os.ReadFile(filepath.Join(dir, "capacity"))
		if err != nil {
			continue
		}
		capacity, err := strconv.ParseFloat(strings.TrimSpace(string(capacityBytes)), 64)
		if err != nil || capacity != capacity {
			continue
		}
		totalCapacity += capacity
		counted++
		if !stateKnown || state == BatteryUnknown {
			statusBytes, err := os.ReadFile(filepath.Join(dir, "status"))
			if err != nil {
				state = BatteryUnknown
				stateKnown = true
				continue
			}
			state = mapLinuxStatus(string(statusBytes))
			stateKnown = true
		}
	}

	if counted == 0 {
		return nil
	}
	return &BatteryStatus{
		Percent: clampPercent(totalCapacity / float64(counted)),
		State:   state,
	}
}

var pmsetPercentRe = regexp.MustCompile(`(\d+)%`)

// ParsePmsetBattery 解析 macOS `pmset -g batt` 的第一行电池信息。
func ParsePmsetBattery(output string) *BatteryStatus {
	for _, line := range strings.Split(output, "\n") {
		match := pmsetPercentRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		lower := strings.ToLower(line)
		state := BatteryUnknown
		switch {
		case strings.Contains(lower, "discharging"):
			state = BatteryDischarging
		case strings.Contains(lower, "charging"):
			state = BatteryCharging
		case strings.Contains(lower, "charged"):
			state = BatteryFull
		case strings.Contains(lower, "ac attached"):
			state = BatteryIdle
		}
		percent, _ := strconv.Atoi(match[1])
		return &BatteryStatus{Percent: clampPercent(float64(percent)), State: state}
	}
	return nil
}

func mapWindowsStatus(raw float64) BatteryState {
	switch raw {
	case 6, 7, 8, 9:
		return BatteryCharging
	case 2:
		// 2 = 已接电源但充电状态未知。
		return BatteryIdle
	case 3:
		return BatteryFull
	case 1, 4, 5, 11:
		return BatteryDischarging
	default:
		return BatteryUnknown
	}
}

// ParseWindowsBattery 解析 PowerShell 输出的 Win32_Battery JSON 行。
func ParseWindowsBattery(output string) *BatteryStatus {
	var parsed any
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		return nil
	}
	row := parsed
	if arr, ok := parsed.([]any); ok {
		if len(arr) == 0 {
			return nil
		}
		row = arr[0]
	}
	entries, ok := row.(map[string]any)
	if !ok {
		return nil
	}
	percentRaw, ok := entries["EstimatedChargeRemaining"].(float64)
	if !ok {
		return nil
	}
	statusRaw, ok := entries["BatteryStatus"].(float64)
	state := BatteryUnknown
	if ok {
		state = mapWindowsStatus(statusRaw)
	}
	return &BatteryStatus{Percent: clampPercent(percentRaw), State: state}
}

func runQuietly(command string, args []string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeoutMS*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, args...)
	output, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(output), true
}

func probeBattery(platform string) *BatteryStatus {
	switch platform {
	case "linux":
		return ReadLinuxBattery("/sys/class/power_supply")
	case "darwin":
		output, ok := runQuietly("pmset", []string{"-g", "batt"})
		if !ok {
			return nil
		}
		return ParsePmsetBattery(output)
	case "windows":
		output, ok := runQuietly("powershell.exe", []string{
			"-NoProfile",
			"-NonInteractive",
			"-Command",
			"Get-CimInstance Win32_Battery | Select-Object -First 1 EstimatedChargeRemaining,BatteryStatus | ConvertTo-Json -Compress",
		})
		if !ok {
			return nil
		}
		return ParseWindowsBattery(output)
	}
	return nil
}

// ReadBatteryStatus 读取本机电池；platform 为空时取当前平台。
func ReadBatteryStatus(platform string) *BatteryStatus {
	if platform == "" {
		platform = runtime.GOOS
	}
	now := time.Now()
	batteryCacheMu.Lock()
	defer batteryCacheMu.Unlock()
	if batteryCached != nil && now.Sub(batteryCached.at) < probeCacheMS*time.Millisecond {
		return batteryCached.value
	}
	value := probeBattery(platform)
	batteryCached = &struct {
		at    time.Time
		value *BatteryStatus
	}{at: now, value: value}
	return value
}

// ResetBatteryProbeCache 清空探测缓存（测试缝）。
func ResetBatteryProbeCache() {
	batteryCacheMu.Lock()
	batteryCached = nil
	batteryCacheMu.Unlock()
}

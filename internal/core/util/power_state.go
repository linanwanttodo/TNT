// 读取机器电池状态：Linux sysfs/upower、macOS pmset、Windows Win32_Battery，
// 解析失败一律返回 unknown 字段，绝不猜测成低电量。
//
// 来源：core/util/powerState.ts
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
	"time"
)

// PowerState 是操作系统报告的电池状态；未知值保留 nil。
type PowerState struct {
	Percent  *float64 `json:"percent"`
	Charging *bool    `json:"charging"`
	Plugged  *bool    `json:"plugged"`
	Source   string   `json:"source"` // "battery" | "ac" | "unknown"
}

// PowerStateDeps 是测试可注入的平台依赖。
type PowerStateDeps struct {
	Platform     string
	ReaddirSync  func(dir string) []string
	ReadFileSync func(file string) string
	RunCommand   func(command string, args []string) (string, error)
}

func unknownPowerState() PowerState {
	return PowerState{Source: "unknown"}
}

func clampPowerPercent(value float64) *float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	rounded := math.Round(value)
	if rounded < 0 || rounded > 100 {
		return nil
	}
	return &rounded
}

func clampPercentString(text string) *float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return nil
	}
	return clampPowerPercent(parsed)
}

func boolPtrValue(value bool) *bool { return &value }

// ParseLinuxBatteryStatus 解析 sysfs 的 status/capacity 文本。
func ParseLinuxBatteryStatus(statusText, capacityText string) PowerState {
	percent := clampPercentString(capacityText)
	status := strings.ToLower(strings.TrimSpace(statusText))
	if percent == nil && status == "" {
		return unknownPowerState()
	}
	switch status {
	case "charging":
		return PowerState{Percent: percent, Charging: boolPtrValue(true), Plugged: boolPtrValue(true), Source: "ac"}
	case "discharging":
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(false), Source: "battery"}
	case "full", "not charging":
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(true), Source: "ac"}
	case "empty":
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(false), Source: "battery"}
	default:
		return PowerState{Percent: percent, Source: "unknown"}
	}
}

var (
	upowerPercentPattern = regexp.MustCompile(`(?m)^\s*percentage:\s*([\d.]+)\s*%`)
	upowerStatePattern   = regexp.MustCompile(`(?m)^\s*state:\s*([a-z-]+)`)
)

// ParseUpowerBatteryDump 解析 `upower -d` 输出，取第一个电池设备块。
func ParseUpowerBatteryDump(output string) PowerState {
	blocks := splitUpowerDeviceBlocks(output)
	for _, block := range blocks {
		if !regexp.MustCompile(`(?i)battery`).MatchString(block) {
			continue
		}
		percentMatch := upowerPercentPattern.FindStringSubmatch(block)
		stateMatch := upowerStatePattern.FindStringSubmatch(block)
		if percentMatch == nil && stateMatch == nil {
			continue
		}
		var percent *float64
		if percentMatch != nil {
			percent = clampPercentString(percentMatch[1])
		}
		state := ""
		if stateMatch != nil {
			state = strings.ToLower(stateMatch[1])
		}
		switch state {
		case "charging":
			return PowerState{Percent: percent, Charging: boolPtrValue(true), Plugged: boolPtrValue(true), Source: "ac"}
		case "discharging":
			return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(false), Source: "battery"}
		case "fully-charged":
			return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(true), Source: "ac"}
		default:
			return PowerState{Percent: percent, Source: "unknown"}
		}
	}
	return unknownPowerState()
}

// splitUpowerDeviceBlocks 按 `\n(?=Device:)` 切分 upower 设备块。
func splitUpowerDeviceBlocks(output string) []string {
	lines := strings.Split(output, "\n")
	var blocks []string
	var current []string
	for _, line := range lines {
		if strings.HasPrefix(line, "Device:") && len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		blocks = append(blocks, strings.Join(current, "\n"))
	}
	return blocks
}

var (
	pmsetPercentPattern = regexp.MustCompile(`(\d{1,3})%`)
	pmsetDrawingPattern = regexp.MustCompile(`(?i)Now drawing from '([^']+)'`)
	pmsetPercentLine    = regexp.MustCompile(`\d{1,3}%`)
)

// ParsePmsetPowerState 解析 macOS `pmset -g batt` 输出。
func ParsePmsetPowerState(output string) PowerState {
	percentMatch := pmsetPercentPattern.FindStringSubmatch(output)
	var percent *float64
	if percentMatch != nil {
		percent = clampPercentString(percentMatch[1])
	}
	drawingFrom := ""
	if match := pmsetDrawingPattern.FindStringSubmatch(output); match != nil {
		drawingFrom = match[1]
	}
	state := ""
	for _, line := range strings.Split(output, "\n") {
		if pmsetPercentLine.MatchString(line) && strings.Contains(line, ";") {
			parts := strings.Split(line, ";")
			if len(parts) > 1 {
				state = strings.ToLower(strings.TrimSpace(parts[1]))
			}
			break
		}
	}
	if percentMatch == nil && drawingFrom == "" && state == "" {
		return unknownPowerState()
	}
	onBattery := regexp.MustCompile(`(?i)battery power`).MatchString(drawingFrom) || state == "discharging"
	if onBattery {
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(false), Source: "battery"}
	}
	charging := regexp.MustCompile(`charging|finishing charge`).MatchString(state)
	onAc := regexp.MustCompile(`(?i)ac power`).MatchString(drawingFrom) || charging || state == "charged"
	result := PowerState{Percent: percent, Source: "unknown"}
	if charging {
		result.Charging = boolPtrValue(true)
	} else if onAc {
		result.Charging = boolPtrValue(false)
	}
	if onAc {
		result.Plugged = boolPtrValue(true)
		result.Source = "ac"
	}
	return result
}

// ParseWindowsBatteryJSON 解析 PowerShell `Get-CimInstance Win32_Battery` 的 JSON 输出。
func ParseWindowsBatteryJSON(raw string) PowerState {
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return unknownPowerState()
	}
	var reading map[string]any
	if arr, ok := parsed.([]any); ok {
		if len(arr) > 0 {
			reading, _ = arr[0].(map[string]any)
		}
	} else {
		reading, _ = parsed.(map[string]any)
	}
	if reading == nil {
		return unknownPowerState()
	}

	var percent *float64
	if value, ok := reading["EstimatedChargeRemaining"].(float64); ok {
		percent = clampPowerPercent(value)
	}
	statusValue, hasStatus := reading["BatteryStatus"].(float64)
	if percent == nil && !hasStatus {
		return unknownPowerState()
	}
	if !hasStatus {
		return PowerState{Percent: percent, Source: "unknown"}
	}
	status := int(statusValue)
	switch status {
	case 1, 4, 5:
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(false), Source: "battery"}
	case 3:
		return PowerState{Percent: percent, Charging: boolPtrValue(false), Plugged: boolPtrValue(true), Source: "ac"}
	case 2, 6, 7, 8, 9:
		return PowerState{Percent: percent, Charging: boolPtrValue(status != 2), Plugged: boolPtrValue(true), Source: "ac"}
	default:
		return PowerState{Percent: percent, Source: "unknown"}
	}
}

// IsLowBattery 在已知使用电池且电量不高于阈值时返回 true；未知读数返回 false。
func IsLowBattery(state PowerState, thresholds ...float64) bool {
	threshold := 30.0
	if len(thresholds) > 0 {
		threshold = thresholds[0]
	}
	return state.Percent != nil &&
		*state.Percent <= threshold &&
		state.Plugged != nil &&
		!*state.Plugged
}

// defaultPowerRunCommand 使用 2.5 秒超时执行平台命令。
func defaultPowerRunCommand(command string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, args...)
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func defaultPowerPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func readLinuxPowerState(deps PowerStateDeps) PowerState {
	supplyDir := "/sys/class/power_supply"
	batteryPattern := regexp.MustCompile(`(?i)^BAT`)
	var batteries []string
	for _, name := range deps.ReaddirSync(supplyDir) {
		if batteryPattern.MatchString(name) {
			batteries = append(batteries, name)
		}
	}
	for _, battery := range batteries {
		dir := filepath.Join(supplyDir, battery)
		capacity := deps.ReadFileSync(filepath.Join(dir, "capacity"))
		status := deps.ReadFileSync(filepath.Join(dir, "status"))
		parsed := ParseLinuxBatteryStatus(status, capacity)
		if parsed.Source != "unknown" || parsed.Percent != nil {
			return parsed
		}
	}
	output, err := deps.RunCommand("upower", []string{"-d"})
	if err != nil {
		return unknownPowerState()
	}
	return ParseUpowerBatteryDump(output)
}

// GetPowerState 读取当前电源状态；任何平台工具缺失或输出异常都落到 unknown。
func GetPowerState(deps PowerStateDeps) PowerState {
	platform := deps.Platform
	if platform == "" {
		platform = defaultPowerPlatform()
	}
	if deps.ReaddirSync == nil {
		deps.ReaddirSync = func(dir string) []string {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			return names
		}
	}
	if deps.ReadFileSync == nil {
		deps.ReadFileSync = func(file string) string {
			data, err := os.ReadFile(file)
			if err != nil {
				return ""
			}
			return string(data)
		}
	}
	if deps.RunCommand == nil {
		deps.RunCommand = defaultPowerRunCommand
	}

	switch platform {
	case "linux":
		return readLinuxPowerState(deps)
	case "darwin":
		output, err := deps.RunCommand("pmset", []string{"-g", "batt"})
		if err != nil {
			return unknownPowerState()
		}
		return ParsePmsetPowerState(output)
	case "win32":
		output, err := deps.RunCommand("powershell.exe", []string{
			"-NoProfile",
			"-NonInteractive",
			"-Command",
			"Get-CimInstance Win32_Battery | Select-Object -First 1 EstimatedChargeRemaining,BatteryStatus | ConvertTo-Json -Compress",
		})
		if err != nil {
			return unknownPowerState()
		}
		return ParseWindowsBatteryJSON(output)
	default:
		return unknownPowerState()
	}
}

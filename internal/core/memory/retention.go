// 记忆保留计划：决定哪些记忆保持活跃、哪些归档。
// 三种原因会退休一条记忆：过期、被其他记忆替代、超出容量上限。
// 这里从不删除文件，退休只是归档到同级 archive/ 目录。
//
// 来源：core/memory/retention.ts
package memory

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ArchiveReason 是归档原因。
type ArchiveReason string

const (
	ArchiveReasonExpired      ArchiveReason = "expired"
	ArchiveReasonSuperseded   ArchiveReason = "superseded"
	ArchiveReasonOverCapacity ArchiveReason = "over-capacity"
)

// ArchivedMemory 是一条被归档的记忆及其原因。
type ArchivedMemory struct {
	Header MemoryHeader
	Reason ArchiveReason
}

// RetentionPlan 是保留计划的结果。
type RetentionPlan struct {
	// Active 仍被召回，按最新优先。
	Active   []MemoryHeader
	Archived []ArchivedMemory
}

// DefaultMaxActive 是活跃记忆的默认上限。
const DefaultMaxActive = MaxActiveMemories

// IsExpired 报告记忆是否过期；expires 包含当天（当天即过期）。
func IsExpired(header MemoryHeader, today string) bool {
	return header.Expires != "" && header.Expires <= today
}

// SupersededSlugs 返回被活跃记忆声明替代的 slug；已过期的替代声明无效。
func SupersededSlugs(headers []MemoryHeader, today string) map[string]struct{} {
	replaced := make(map[string]struct{})
	for _, header := range headers {
		if IsExpired(header, today) {
			continue
		}
		for _, slug := range header.Supersedes {
			if slug != header.Slug {
				replaced[slug] = struct{}{}
			}
		}
	}
	return replaced
}

// PlanRetention 计算活跃集合和归档集合。maxActive 为 nil 时使用 DefaultMaxActive。
func PlanRetention(headers []MemoryHeader, today string, maxActive *int) RetentionPlan {
	maxCount := DefaultMaxActive
	if maxActive != nil {
		maxCount = *maxActive
	}
	if maxCount < 0 {
		maxCount = 0
	}
	superseded := SupersededSlugs(headers, today)

	surviving := make([]MemoryHeader, 0, len(headers))
	archived := make([]ArchivedMemory, 0)

	for _, header := range headers {
		if IsExpired(header, today) {
			archived = append(archived, ArchivedMemory{Header: header, Reason: ArchiveReasonExpired})
		} else if _, ok := superseded[header.Slug]; ok {
			archived = append(archived, ArchivedMemory{Header: header, Reason: ArchiveReasonSuperseded})
		} else {
			surviving = append(surviving, header)
		}
	}

	sort.SliceStable(surviving, func(i, j int) bool {
		a, b := surviving[i], surviving[j]
		if a.Updated != b.Updated {
			return a.Updated > b.Updated
		}
		return a.Slug < b.Slug
	})

	if len(surviving) > maxCount {
		for _, header := range surviving[maxCount:] {
			archived = append(archived, ArchivedMemory{Header: header, Reason: ArchiveReasonOverCapacity})
		}
		surviving = surviving[:maxCount]
	}

	return RetentionPlan{Active: surviving, Archived: archived}
}

// DuplicateGroup 是描述归一化后相同的记忆分组。
type DuplicateGroup struct {
	Description string
	Slugs       []string
}

var whitespaceRe = regexp.MustCompile(`\s+`)

// DuplicateGroups 报告描述相同的记忆（仅报告，不合并）；空描述不参与。
func DuplicateGroups(headers []MemoryHeader) []DuplicateGroup {
	byDescription := make(map[string][]string)
	order := make([]string, 0)
	for _, header := range headers {
		key := strings.ToLower(strings.TrimSpace(whitespaceRe.ReplaceAllString(header.Description, " ")))
		if key == "" {
			continue
		}
		if _, ok := byDescription[key]; !ok {
			order = append(order, key)
		}
		byDescription[key] = append(byDescription[key], header.Slug)
	}

	groups := make([]DuplicateGroup, 0)
	for _, description := range order {
		slugs := byDescription[description]
		if len(slugs) > 1 {
			sorted := append([]string(nil), slugs...)
			sort.Strings(sorted)
			groups = append(groups, DuplicateGroup{Description: description, Slugs: sorted})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return groups[i].Slugs[0] < groups[j].Slugs[0]
	})
	return groups
}

// FormatMemoryAge 把记忆年龄转成模型可靠理解的说法。
func FormatMemoryAge(updated, today string) string {
	days := DaysBetween(updated, today)
	if days == 0 {
		return "today"
	}
	if days == 1 {
		return "yesterday"
	}
	return strconv.Itoa(days) + " days ago"
}

// SnapshotAfterDays 是超过多少天后，召回的旧记忆被标为快照。
const SnapshotAfterDays = 1

// IsSnapshot 报告记忆是否应作为快照呈现。
func IsSnapshot(updated, today string) bool {
	return DaysBetween(updated, today) > SnapshotAfterDays
}

// TodayIso 返回当前 UTC 日期。
func TodayIso(now time.Time) string {
	return IsoDateOf(now)
}

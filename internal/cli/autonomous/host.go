// 自主目标的 CLI 侧接线：目录、存储与“抢到单 leader 锁才启动宿主”的装配。
// 另一个进程（serve / daemon / 编辑器宿主）已经是 leader 时返回 nil，避免并
// 发宿主重复跑同一个目标。
//
// 来源：extensions/cli/src/autonomous/host.ts
package autonomous

import (
	"context"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/scheduled"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// AutonomousGoalsDir 返回存放 goals.json 与逐目标报告日志的目录。
func AutonomousGoalsDir() string {
	return filepath.Join(util.GlobalDir(""), "autonomous")
}

// AutonomousGoalStore 构造默认目录的目标存储。
func AutonomousGoalStore() (*autonomous.AutonomousGoalStore, error) {
	return autonomous.NewAutonomousGoalStore(autonomous.AutonomousGoalStoreOptions{Dir: AutonomousGoalsDir()})
}

// StartAutonomousGoalHost 在本进程抢到单 leader 锁时启动自主目标宿主；
// 另一个进程已经领先时返回 nil。
func StartAutonomousGoalHost(owner string) *autonomous.AutonomousGoalHost {
	dir := AutonomousGoalsDir()
	store, err := autonomous.NewAutonomousGoalStore(autonomous.AutonomousGoalStoreOptions{Dir: dir})
	if err != nil {
		util.SessionLog.Warn("Could not open the autonomous goal store", map[string]any{"error": err.Error()})
		return nil
	}
	host := autonomous.NewAutonomousGoalHost(autonomous.AutonomousGoalHostOptions{
		Store: store,
		Lock:  scheduled.NewSchedulerLock(dir),
		Owner: owner,
		RunGoal: func(_ context.Context, heartbeatContext autonomous.AutonomousHeartbeatContext) (autonomous.AutonomousRunResult, error) {
			return ExecuteAutonomousGoal(heartbeatContext, AutonomousExecutorOptions{})
		},
		OnPowerPaused: func(policy autonomous.AutonomousHostPowerPolicy) {
			if policy.Warning != nil && *policy.Warning != "" {
				util.SessionLog.Warn(*policy.Warning, nil)
			}
		},
	})
	if host.Start() {
		return host
	}
	return nil
}

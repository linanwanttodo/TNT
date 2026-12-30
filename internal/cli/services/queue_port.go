// 在 CLI 界面上排队消息并唤醒轮次执行器；放在独立文件里，避免服务作用域引用流式引擎组。
//
// 来源：extensions/cli/src/services/queuePort.ts
package services

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
)

// EnqueueAndDrain 把消息排入 CLI 消息队列并唤醒轮次执行器。
func EnqueueAndDrain(message string) bool {
	queued := stream.MessageQueueInstance.EnqueueMessage(message, nil, nil)
	TurnRunnerInstance.StartDraining(context.Background(), nil)
	return queued
}

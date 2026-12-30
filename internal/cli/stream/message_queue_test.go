// MessageQueue 的单元测试：入队/出队事件、稳定 id、删除/编辑、定时条目保留。
//
// 来源：extensions/cli/src/stream/messageQueue.test.ts
package stream

import (
	"regexp"
	"testing"
)

var queuedIDPattern = regexp.MustCompile(`^queued-\d+$`)

func drainQueue() {
	for MessageQueueInstance.GetNextMessage() != nil {
		// 用例之间清空单例
	}
}

func TestMessageQueue(t *testing.T) {
	drainQueue()
	t.Cleanup(drainQueue)

	t.Run("enqueues and emits messageQueued", func(t *testing.T) {
		drainQueue()
		received := make(chan *QueuedMessage, 1)
		off := MessageQueueInstance.On("messageQueued", func(payload any) {
			received <- payload.(*QueuedMessage)
		})
		defer off()

		ok := MessageQueueInstance.EnqueueMessage("hello world", nil, nil)
		if !ok {
			t.Fatalf("expected enqueue to return true")
		}
		if got := MessageQueueInstance.GetQueueLength(); got != 1 {
			t.Fatalf("queue length = %d, want 1", got)
		}
		queued := <-received
		if !queuedIDPattern.MatchString(queued.ID) {
			t.Fatalf("id %q does not match queued-<n>", queued.ID)
		}
		if queued.Message != "hello world" {
			t.Fatalf("message = %q, want hello world", queued.Message)
		}
	})

	t.Run("gives every entry a stable id", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("first", nil, nil)
		MessageQueueInstance.EnqueueMessage("second", nil, nil)

		entries := MessageQueueInstance.GetAllMessages()
		if len(entries) != 2 {
			t.Fatalf("entries = %d, want 2", len(entries))
		}
		if entries[0].ID == entries[1].ID {
			t.Fatalf("ids are not unique: %q", entries[0].ID)
		}
		if entries[0].Message != "first" || entries[1].Message != "second" {
			t.Fatalf("messages = %q,%q", entries[0].Message, entries[1].Message)
		}
	})

	t.Run("emits the dequeued entry so a view removes one row", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("first", nil, nil)
		MessageQueueInstance.EnqueueMessage("second", nil, nil)

		received := make(chan *QueuedMessage, 1)
		off := MessageQueueInstance.On("messageDequeued", func(payload any) {
			received <- payload.(*QueuedMessage)
		})
		defer off()

		next := MessageQueueInstance.GetNextMessage()
		if next == nil || next.Message != "first" {
			t.Fatalf("next = %+v, want first", next)
		}
		if got := MessageQueueInstance.GetQueueLength(); got != 1 {
			t.Fatalf("queue length = %d, want 1", got)
		}
		event := <-received
		if event.ID != next.ID {
			t.Fatalf("event id = %q, want %q", event.ID, next.ID)
		}
	})

	t.Run("removes an entry by id", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("first", nil, nil)
		MessageQueueInstance.EnqueueMessage("second", nil, nil)
		target := MessageQueueInstance.GetAllMessages()[0]

		removed := MessageQueueInstance.RemoveMessage(target.ID)
		if removed == nil || removed.Message != "first" {
			t.Fatalf("removed = %+v, want first", removed)
		}
		entries := MessageQueueInstance.GetAllMessages()
		if len(entries) != 1 || entries[0].Message != "second" {
			t.Fatalf("entries = %+v, want [second]", entries)
		}
		if got := MessageQueueInstance.RemoveMessage("missing"); got != nil {
			t.Fatalf("removing missing id = %+v, want nil", got)
		}
	})

	t.Run("updates one entry without moving its position", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("first", nil, nil)
		MessageQueueInstance.EnqueueMessage("second", nil, nil)
		target := MessageQueueInstance.GetAllMessages()[1]

		if !MessageQueueInstance.UpdateMessage(target.ID, "edited") {
			t.Fatalf("first update should return true")
		}
		entries := MessageQueueInstance.GetAllMessages()
		if entries[0].Message != "first" || entries[1].Message != "edited" {
			t.Fatalf("messages = %q,%q", entries[0].Message, entries[1].Message)
		}
		if MessageQueueInstance.UpdateMessage(target.ID, "edited") {
			t.Fatalf("unchanged update should return false")
		}
	})

	t.Run("keeps a scheduled entry when an interrupt clears the queue", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("typed while it ran", nil, nil)
		MessageQueueInstance.EnqueueMessage("scheduled prompt", nil, nil, EnqueueOptions{
			Origin:       "scheduled",
			AutomationID: "auto-1",
		})
		MessageQueueInstance.EnqueueMessage("also typed", nil, nil)

		remaining := MessageQueueInstance.ClearMessages(ClearOptions{PreserveScheduled: true})
		if remaining != 1 {
			t.Fatalf("remaining = %d, want 1", remaining)
		}
		entries := MessageQueueInstance.GetAllMessages()
		if len(entries) != 1 || entries[0].Message != "scheduled prompt" {
			t.Fatalf("entries = %+v, want [scheduled prompt]", entries)
		}
		if entries[0].AutomationID != "auto-1" {
			t.Fatalf("automationId = %q, want auto-1", entries[0].AutomationID)
		}
	})

	t.Run("does not announce a full clear when scheduled entries survive", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("typed", nil, nil)
		MessageQueueInstance.EnqueueMessage("scheduled prompt", nil, nil, EnqueueOptions{
			Origin:       "scheduled",
			AutomationID: "auto-1",
		})
		cleared := 0
		var removed []*QueuedMessage
		offCleared := MessageQueueInstance.On("messageCleared", func(any) { cleared++ })
		offRemoved := MessageQueueInstance.On("messageRemoved", func(payload any) {
			removed = append(removed, payload.(*QueuedMessage))
		})
		defer offCleared()
		defer offRemoved()

		MessageQueueInstance.ClearMessages(ClearOptions{PreserveScheduled: true})

		if cleared != 0 {
			t.Fatalf("messageCleared fired %d times, want 0", cleared)
		}
		if len(removed) != 1 {
			t.Fatalf("messageRemoved fired %d times, want 1", len(removed))
		}
		if removed[0].Message != "typed" {
			t.Fatalf("removed message = %q, want typed", removed[0].Message)
		}
	})

	t.Run("clears every waiting entry on reset", func(t *testing.T) {
		drainQueue()
		MessageQueueInstance.EnqueueMessage("first", nil, nil)
		MessageQueueInstance.EnqueueMessage("second", nil, nil)

		MessageQueueInstance.ClearMessages()

		if entries := MessageQueueInstance.GetAllMessages(); len(entries) != 0 {
			t.Fatalf("entries = %+v, want empty", entries)
		}
		if got := MessageQueueInstance.GetQueueLength(); got != 0 {
			t.Fatalf("queue length = %d, want 0", got)
		}
	})
}

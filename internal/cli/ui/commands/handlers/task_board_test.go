// /tasks 处理器测试（翻译自 taskBoard.test.ts）。
package handlers

import (
	"reflect"
	"testing"
)

func TestHandleTaskBoard(t *testing.T) {
	if got := HandleTaskBoard(); !reflect.DeepEqual(got, SlashCommandResult{OpenTaskBoard: true}) {
		t.Fatalf("HandleTaskBoard() = %+v, want {OpenTaskBoard: true}", got)
	}
}

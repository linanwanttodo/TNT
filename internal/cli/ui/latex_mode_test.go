// latexMode 的单元测试，逐条对应 TS 的 latexMode.test.ts。
//
// 来源：extensions/cli/src/ui/latexMode.test.ts
package ui

import "testing"

func TestLatexMode(t *testing.T) {
	origReader := readLatexMathSetting
	t.Cleanup(func() {
		ResetLatexMathForTests()
		readLatexMathSetting = origReader
	})

	setSaved := func(value string, present bool) {
		calls := 0
		readLatexMathSetting = func() (string, bool) {
			calls++
			return value, present
		}
	}

	t.Run("is on when no setting has ever been saved", func(t *testing.T) {
		ResetLatexMathForTests()
		readLatexMathSetting = func() (string, bool) { return "", false }
		if !IsLatexMathEnabled() {
			t.Fatal("expected enabled by default")
		}
	})

	t.Run("reads a saved off", func(t *testing.T) {
		ResetLatexMathForTests()
		setSaved("off", true)
		if IsLatexMathEnabled() {
			t.Fatal("expected disabled")
		}
	})

	t.Run("reads a saved on", func(t *testing.T) {
		ResetLatexMathForTests()
		setSaved("on", true)
		if !IsLatexMathEnabled() {
			t.Fatal("expected enabled")
		}
	})

	t.Run("asks settings once per process", func(t *testing.T) {
		ResetLatexMathForTests()
		calls := 0
		readLatexMathSetting = func() (string, bool) {
			calls++
			return "off", true
		}
		IsLatexMathEnabled()
		IsLatexMathEnabled()
		if calls != 1 {
			t.Fatalf("expected one settings read, got %d", calls)
		}
	})

	t.Run("keeps the live value until it is reset", func(t *testing.T) {
		ResetLatexMathForTests()
		readLatexMathSetting = func() (string, bool) { return "on", true }
		SetLatexMathEnabled(false)
		if IsLatexMathEnabled() {
			t.Fatal("expected live false")
		}
		ResetLatexMathForTests()
		if !IsLatexMathEnabled() {
			t.Fatal("expected reset to re-read on")
		}
	})

	t.Run("accepts the words a reader would type", func(t *testing.T) {
		for _, value := range []string{"on", "ON", " true ", "enabled"} {
			got, ok := ParseLatexMode(value)
			if !ok || !got {
				t.Fatalf("%q: got %v ok=%v", value, got, ok)
			}
		}
		for _, value := range []string{"off", "Off", "false", "disabled"} {
			got, ok := ParseLatexMode(value)
			if !ok || got {
				t.Fatalf("%q: got %v ok=%v", value, got, ok)
			}
		}
		if _, ok := ParseLatexMode("maybe"); ok {
			t.Fatal("expected unknown value")
		}
	})
}

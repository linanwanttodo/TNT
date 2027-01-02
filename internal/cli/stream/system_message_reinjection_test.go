// 系统消息按 section 重新注入测试：保持前缀字节、只追加变化 section，压缩后整段重述。
//
// 来源：extensions/cli/src/stream/systemMessageReinjection.test.ts
package stream_test

import (
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

const reinjectionEnvironmentV1 = `
Here is useful information about the environment you are running in:
<env>
Working directory: /repo
Is directory a git repo: true
Platform: linux
Today's date: 2026-11-06
</env>

As you answer the user's questions, you can use the following context:

<context name="gitStatus">This is the git status at the start of the conversation. Note that this status is a snapshot in time, and will not update during the conversation.

 M src/a.ts
</context>`

const reinjectionOutputStyleV1 = "\n\n<context name=\"outputStyle\" source=\"compact\">\nBe brief.\n</context>"

func reinjectionEnvironmentV2() string {
	return strings.Replace(reinjectionEnvironmentV1, " M src/a.ts", "M src/a.ts\nM src/b.ts", 1)
}

func reinjectionOutputStyleV2() string {
	return strings.Replace(reinjectionOutputStyleV1, "Be brief.", "Be terse.", 1)
}

func planVerdictActions(verdicts []corestream.SectionReinjectionVerdict) []string {
	actions := make([]string, len(verdicts))
	for i, verdict := range verdicts {
		actions[i] = verdict.Action
	}
	return actions
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestRenderSectionLineDiff(t *testing.T) {
	t.Run("names removed entries as unavailable and keeps additions explicit", func(t *testing.T) {
		diff := corestream.RenderSectionLineDiff("a\nb\nc", "b\nc\nd")
		want := "<removed status=\"unavailable\">a</removed>\n<added>d</added>"
		if diff != want {
			t.Fatalf("diff = %q, want %q", diff, want)
		}
	})

	t.Run("returns nothing when the lines are identical", func(t *testing.T) {
		if diff := corestream.RenderSectionLineDiff("a\nb", "b\na"); diff != "" {
			t.Fatalf("diff = %q, want empty", diff)
		}
	})
}

func TestPlanSectionReinjection(t *testing.T) {
	t.Run("injects everything when no baseline exists", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections: []corestream.SectionInput{
				{ID: "base", Text: "BASE"},
				{ID: "environment", Text: reinjectionEnvironmentV1},
			},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if plan.PrefixText != "BASE"+reinjectionEnvironmentV1 {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if len(plan.Appends) != 0 {
			t.Fatalf("appends = %#v", plan.Appends)
		}
		if got := planVerdictActions(plan.PerSection); !equalStrings(got, []string{"full", "full"}) {
			t.Fatalf("actions = %#v", got)
		}
		if via := baselines.ByID["environment"].Told.Via; via != "prefix" {
			t.Fatalf("told.via = %q, want prefix", via)
		}
	})

	t.Run("omits a section that is unchanged between rounds", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		sections := []corestream.SectionInput{
			{ID: "base", Text: "BASE"},
			{ID: "environment", Text: reinjectionEnvironmentV1},
		}
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections: sections, Baselines: baselines, RetainedHistory: "", ExistingUpdates: []string{}, CarriesInHistory: true,
		})
		second := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections: sections, Baselines: baselines, RetainedHistory: "", ExistingUpdates: []string{}, CarriesInHistory: true,
		})
		if second.PrefixText != "BASE"+reinjectionEnvironmentV1 {
			t.Fatalf("prefixText = %q", second.PrefixText)
		}
		if len(second.Appends) != 0 {
			t.Fatalf("appends = %#v", second.Appends)
		}
		if got := planVerdictActions(second.PerSection); !equalStrings(got, []string{"unchanged", "unchanged"}) {
			t.Fatalf("actions = %#v", got)
		}
	})

	t.Run("keeps the prefix bytes and appends only the environment delta", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "environment", Text: reinjectionEnvironmentV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "environment", Text: reinjectionEnvironmentV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if plan.PrefixText != reinjectionEnvironmentV1 {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if len(plan.Appends) != 1 {
			t.Fatalf("appends = %#v", plan.Appends)
		}
		for _, want := range []string{
			`<removed status="unavailable"> M src/a.ts</removed>`,
			"<added>M src/a.ts</added>",
			"<added>M src/b.ts</added>",
		} {
			if !strings.Contains(plan.Appends[0], want) {
				t.Fatalf("append = %q, want %q", plan.Appends[0], want)
			}
		}
		if len(plan.PerSection) != 1 || plan.PerSection[0].ID != "environment" || plan.PerSection[0].Action != "diff" {
			t.Fatalf("perSection = %+v", plan.PerSection)
		}
		baseline := baselines.ByID["environment"]
		if baseline.Told.Via != "append" {
			t.Fatalf("told.via = %q, want append", baseline.Told.Via)
		}
		if baseline.Told.Snapshot.Hash != corestream.HashSectionText(reinjectionEnvironmentV2()) {
			t.Fatalf("told hash = %q", baseline.Told.Snapshot.Hash)
		}
		if baseline.Prefix.Snapshot.Text != reinjectionEnvironmentV1 {
			t.Fatalf("prefix text = %q", baseline.Prefix.Snapshot.Text)
		}
	})

	t.Run("restates a text section whole through the append channel", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if plan.PrefixText != reinjectionOutputStyleV1 {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if !equalStrings(plan.Appends, []string{reinjectionOutputStyleV2()}) {
			t.Fatalf("appends = %#v", plan.Appends)
		}
	})

	t.Run("does not append a delta twice once the model has been told", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		var history []string
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		changed := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  strings.Join(history, "\n"),
			ExistingUpdates:  history,
			CarriesInHistory: true,
		})
		history = append(history, changed.Appends...)

		third := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  strings.Join(history, "\n"),
			ExistingUpdates:  history,
			CarriesInHistory: true,
		})
		if len(third.Appends) != 0 {
			t.Fatalf("appends = %#v", third.Appends)
		}
		if third.PrefixText != reinjectionOutputStyleV1 {
			t.Fatalf("prefixText = %q", third.PrefixText)
		}
		if len(third.PerSection) != 1 || third.PerSection[0].ID != "outputStyle" || third.PerSection[0].Action != "unchanged" {
			t.Fatalf("perSection = %+v", third.PerSection)
		}
	})

	t.Run("falls back to a full injection when compaction ate the appended update", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if plan.PrefixText != reinjectionOutputStyleV2() {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if len(plan.Appends) != 0 {
			t.Fatalf("appends = %#v", plan.Appends)
		}
		if len(plan.PerSection) != 1 || plan.PerSection[0].ID != "outputStyle" || plan.PerSection[0].Action != "full" {
			t.Fatalf("perSection = %+v", plan.PerSection)
		}
	})

	t.Run("rewrites the whole prefix when the dialect cannot carry appends", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: false,
		})
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: false,
		})
		if plan.PrefixText != reinjectionOutputStyleV2() {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if len(plan.Appends) != 0 {
			t.Fatalf("appends = %#v", plan.Appends)
		}
		if len(plan.PerSection) != 1 || plan.PerSection[0].ID != "outputStyle" || plan.PerSection[0].Action != "full" {
			t.Fatalf("perSection = %+v", plan.PerSection)
		}
	})

	t.Run("rewrites the whole prefix when the base prompt changes", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "base", Text: "FULL PROMPT"}, {ID: "fullMode", Text: "FULL CONTEXT"}, {ID: "environment", Text: reinjectionEnvironmentV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		plan := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "base", Text: "COMPACT PROMPT"}, {ID: "environment", Text: reinjectionEnvironmentV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if !plan.PrefixRewritten {
			t.Fatal("base prompt change must rewrite the prefix")
		}
		if plan.PrefixText != "COMPACT PROMPT"+reinjectionEnvironmentV1 {
			t.Fatalf("prefixText = %q", plan.PrefixText)
		}
		if len(plan.Appends) != 0 {
			t.Fatalf("appends = %#v", plan.Appends)
		}
		if got := planVerdictActions(plan.PerSection); !equalStrings(got, []string{"full", "full"}) {
			t.Fatalf("actions = %#v", got)
		}
		if _, stale := baselines.ByID["fullMode"]; stale {
			t.Fatal("dropped fullMode section must not survive the rewrite")
		}
	})

	t.Run("clears its baselines idempotently", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "base", Text: "BASE"}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		corestream.ClearSectionBaselines(baselines)
		corestream.ClearSectionBaselines(baselines)
		if len(baselines.ByID) != 0 {
			t.Fatalf("byId size = %d, want 0", len(baselines.ByID))
		}
	})

	t.Run("reinjected everything whole after a compaction cleared the baselines", func(t *testing.T) {
		baselines := corestream.CreateSectionBaselines()
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV1}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		corestream.ClearSectionBaselines(baselines)
		after := corestream.PlanSectionReinjection(corestream.PlanSectionReinjectionInput{
			Sections:         []corestream.SectionInput{{ID: "outputStyle", Text: reinjectionOutputStyleV2()}},
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		if after.PrefixText != reinjectionOutputStyleV2() {
			t.Fatalf("prefixText = %q", after.PrefixText)
		}
		if len(after.Appends) != 0 {
			t.Fatalf("appends = %#v", after.Appends)
		}
		if len(after.PerSection) != 1 || after.PerSection[0].ID != "outputStyle" || after.PerSection[0].Action != "full" {
			t.Fatalf("perSection = %+v", after.PerSection)
		}
		if via := baselines.ByID["outputStyle"].Told.Via; via != "prefix" {
			t.Fatalf("told.via = %q, want prefix", via)
		}
	})
}

package progress

import "testing"

func TestStageIndex(t *testing.T) {
	stages := []Stage{"a", "b", "c"}

	if got := StageIndex(stages, "b"); got != 1 {
		t.Errorf("StageIndex() = %d，期望 1", got)
	}
	// 不在清单里的阶段退回第 0 步，而不是越界或 -1。
	if got := StageIndex(stages, "z"); got != 0 {
		t.Errorf("未知阶段应返回 0，实际 %d", got)
	}
	if got := StageIndex(nil, "a"); got != 0 {
		t.Errorf("空清单应返回 0，实际 %d", got)
	}
}

func TestReportAndFail(t *testing.T) {
	var got []Progress
	report := func(p Progress) { got = append(got, p) }

	Report(report, "stage-1")
	Fail(report, "stage-2")

	if len(got) != 2 {
		t.Fatalf("应收到 2 次汇报，实际 %d", len(got))
	}
	if got[0].Stage != "stage-1" || got[0].Failed {
		t.Errorf("普通汇报不应带失败标记：%+v", got[0])
	}
	if got[1].Stage != "stage-2" || !got[1].Failed {
		t.Errorf("失败汇报应带失败标记：%+v", got[1])
	}
}

func TestReportNilIsSafe(t *testing.T) {
	// 调用方不关心进度时传 nil，各处实现都必须能安全跳过。
	Report(nil, "stage")
	Fail(nil, "stage")
}

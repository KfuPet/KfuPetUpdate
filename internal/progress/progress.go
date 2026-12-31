// Package progress 定义各流程与界面之间的进度契约。
//
// Stage 的取值本身就是展示文案，因此各个流程包直接声明自己的阶段常量即可，
// 界面拿到的列表可以直接渲染，不必再维护一份"枚举 → 文案"的映射表。
package progress

// Stage 描述流程所处的阶段。
type Stage string

// Progress 是一次进度汇报。
type Progress struct {
	Stage Stage   // 当前阶段
	Done  int64   // 已完成字节（仅下载阶段有效）
	Total int64   // 总字节，0 表示未知
	Speed float64 // 下载速度（字节/秒），非下载阶段为 0
	// Failed 表示该阶段失败。流程可能继续（如运行环境失败只作降级处理），
	// 但界面必须把它画成失败，而不是随流程推进画成"已完成"的对勾。
	Failed bool
}

// Func 接收一次进度汇报；为 nil 表示调用方不关心进度，各处实现都已判空。
type Func func(Progress)

// Report 汇报一个不带字节进度的阶段。
func Report(report Func, stage Stage) {
	if report != nil {
		report(Progress{Stage: stage})
	}
}

// Fail 汇报某个阶段失败。
// 流程可能继续，界面据此把它画成失败而非对勾。
func Fail(report Func, stage Stage) {
	if report != nil {
		report(Progress{Stage: stage, Failed: true})
	}
}

// StageIndex 返回阶段在给定步骤序列中的序号；找不到时返回 0。
// 序号用于在步骤清单上定位"当前走到哪一步"，找不到说明汇报的阶段不在本次清单里，
// 退回第 0 步比越界更好。
func StageIndex(stages []Stage, stage Stage) int {
	for i, s := range stages {
		if s == stage {
			return i
		}
	}
	return 0
}

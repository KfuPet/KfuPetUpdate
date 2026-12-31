package deploy

import (
	"reflect"
	"testing"

	"kfupet-installer/internal/progress"
)

// 步骤清单是界面唯一的进度依据，顺序错了用户就会看到"跳步"。
func TestInstallStages(t *testing.T) {
	tests := []struct {
		name string
		opts InstallOptions
		want []progress.Stage
	}{
		{
			name: "带运行环境与快捷方式时包含全部步骤",
			opts: InstallOptions{Desktop: true, InstallEnv: true},
			want: []progress.Stage{
				StageEnvDownloading, StageEnvInstalling,
				StageDownloading, StageVerifying, StageExtracting, StageApplying,
				StageUpdatingUpdater, StageShortcuts, StageRegistering,
			},
		},
		{
			name: "不需要运行环境时跳过两个环境步骤",
			opts: InstallOptions{StartMenu: true},
			want: []progress.Stage{
				StageDownloading, StageVerifying, StageExtracting, StageApplying,
				StageUpdatingUpdater, StageShortcuts, StageRegistering,
			},
		},
		{
			name: "不建快捷方式时没有快捷方式步骤",
			opts: InstallOptions{},
			want: []progress.Stage{
				StageDownloading, StageVerifying, StageExtracting, StageApplying,
				StageUpdatingUpdater, StageRegistering,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InstallStages(tt.opts); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("InstallStages() = %v，期望 %v", got, tt.want)
			}
		})
	}
}

func TestUpgradeStages(t *testing.T) {
	// 由桌宠拉起时多一步等待；其余与安装共用（升级不装环境、不建快捷方式）。
	withWait := UpgradeStages(true)
	if withWait[0] != StageWaitingKfuPet || withWait[1] != StageCheckingVersion {
		t.Errorf("带等待的升级步骤开头不对：%v", withWait)
	}
	withoutWait := UpgradeStages(false)
	if withoutWait[0] != StageCheckingVersion {
		t.Errorf("不带等待的升级步骤应从检查版本开始：%v", withoutWait)
	}
	if len(withWait) != len(withoutWait)+1 {
		t.Errorf("两者应只差一步等待：%d vs %d", len(withWait), len(withoutWait))
	}
}

func TestRepairStages(t *testing.T) {
	tests := []struct {
		name       string
		core       bool
		updater    bool
		wantStages int
	}{
		{"只修本地项", false, false, 2},
		{"要补本体文件", true, false, 6},
		{"只补常驻副本", false, true, 3},
		{"两者都要", true, true, 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stages := RepairStages(tt.core, tt.updater)
			if len(stages) != tt.wantStages {
				t.Errorf("步骤数 = %d，期望 %d：%v", len(stages), tt.wantStages, stages)
			}
			// 体检永远是第一步，收尾永远是修复安装信息。
			if stages[0] != StageRepairChecking {
				t.Errorf("第一步应为体检：%v", stages)
			}
			if stages[len(stages)-1] != StageRepairLocal {
				t.Errorf("最后一步应为修复安装信息：%v", stages)
			}
		})
	}
}

func TestResolveTargetFillsVolumeRoot(t *testing.T) {
	// 直接选了盘符根时补一层目录名，避免几百个文件撒在整块盘根下。
	if got, want := ResolveTarget(`F:\`), `F:\KfuPet`; got != want {
		t.Errorf("ResolveTarget() = %q，期望 %q", got, want)
	}
	// 已经是具体目录时原样返回。
	if got, want := ResolveTarget(`F:\Games`), `F:\Games`; got != want {
		t.Errorf("ResolveTarget() = %q，期望 %q", got, want)
	}
}

func TestValidateDir(t *testing.T) {
	if err := ValidateDir("  "); err == nil {
		t.Error("空路径应当报错")
	}
	if err := ValidateDir(`F:\`); err == nil {
		t.Error("盘符根应当报错")
	}
	if err := ValidateDir(`F:\KfuPet`); err != nil {
		t.Errorf("正常目录不该报错：%v", err)
	}
}

func TestIsRootFileName(t *testing.T) {
	// 清单来自网络，带分隔符或上跳的路径一律不认。
	for _, bad := range []string{"", ".", "..", `a/b.dll`, `..\evil.exe`} {
		if isRootFileName(bad) {
			t.Errorf("%q 不应被当成根级文件名", bad)
		}
	}
	for _, ok := range []string{"KfuPet.exe", "KfuPet.dll"} {
		if !isRootFileName(ok) {
			t.Errorf("%q 应被当成根级文件名", ok)
		}
	}
}

func TestUpdaterVersionTextTrimsZeroSegments(t *testing.T) {
	// 资源里的四段版本（2.0.0.0）与清单里的三段版本（2.0.0）必须显示成同一个，
	// 否则同一份安装器会看起来像两个版本。实现是把末尾的 0 段全部去掉。
	if a, b := updaterVersionText("2.0.0.0"), updaterVersionText("2.0.0"); a != b {
		t.Errorf("同一版本号的两种写法显示不一致：%q vs %q", a, b)
	}
	if got, want := updaterVersionText("2.1.0.0"), "2.1"; got != want {
		t.Errorf("updaterVersionText() = %q，期望 %q", got, want)
	}
}

func TestVersionText(t *testing.T) {
	if got, want := VersionText("v1.2.3"), "v1.2.3"; got != want {
		t.Errorf("VersionText() = %q，期望 %q", got, want)
	}
	// 空版本号显示"未知"，避免界面上出现一个孤零零的 "v"。
	if got, want := VersionText(""), "未知"; got != want {
		t.Errorf("VersionText() = %q，期望 %q", got, want)
	}
}

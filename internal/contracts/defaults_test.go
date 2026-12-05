package contracts

import "testing"

// 选中「未设置」与「选过默认值」是两件事：前者补成当前默认值，后者是用户的
// 选择，即便那个值曾经也是默认值。
func TestSettingsNormalizeFillsUnsetChoicesOnly(t *testing.T) {
	settings := Settings{}
	settings.Normalize()
	if settings.WorkflowMode != DefaultWorkflowMode || settings.General.ThreadNamingModel != DefaultThreadNamingModel {
		t.Fatalf("unset choices were not filled with the current defaults: %+v", settings)
	}
	settings = Settings{
		WorkflowMode: WorkflowModeDisabled,
		General:      GeneralSettings{ThreadNamingModel: "first-message"},
	}
	settings.Normalize()
	if settings.WorkflowMode != WorkflowModeDisabled || settings.General.ThreadNamingModel != "first-message" {
		t.Fatalf("saved choices were overwritten: %+v", settings)
	}
	settings = Settings{General: GeneralSettings{ThreadNamingModel: "provider/model"}}
	settings.Normalize()
	if settings.General.ThreadNamingModel != "provider/model" {
		t.Fatalf("a configured naming model was overwritten: %q", settings.General.ThreadNamingModel)
	}
}

// 默认值只有一处定义：默认设置本身不能写成与常量不同的字面量。
func TestDefaultSettingsUsesTheNamedDefaults(t *testing.T) {
	settings := DefaultSettings()
	if settings.WorkflowMode != DefaultWorkflowMode || settings.General.ThreadNamingModel != DefaultThreadNamingModel {
		t.Fatalf("default settings drifted from the named defaults: %+v", settings)
	}
}

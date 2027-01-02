package desktop

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/testenv"
)

// The gate protects the boundary between settings page layout and shared
// controls. New controls and visual variants belong in settings_controls.go.
func TestSettingsControlsUseSharedDefinitions(t *testing.T) {
	files, err := filepath.Glob("settings*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no settings source files found")
	}
	for _, filename := range files {
		if strings.HasSuffix(filename, "_test.go") || filename == "settings_controls.go" {
			continue
		}
		source, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		violations, err := inspectSettingsControls(filename, source)
		if err != nil {
			t.Fatal(err)
		}
		for _, violation := range violations {
			t.Errorf("%s: %s", violation.position, violation.message)
		}
	}
}

// Outside settings, existing specialized native controls retain their own
// implementation. Shared buttons still own their appearance in every caller.
func TestSettingsControlsSharedButtonsAcrossDesktop(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range files {
		if strings.HasSuffix(filename, "_test.go") || filename == "settings_controls.go" {
			continue
		}
		source, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		violations, err := inspectSettingsControlsScope(filename, source, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, violation := range violations {
			t.Errorf("%s: %s", violation.position, violation.message)
		}
	}
}

type settingsControlViolation struct {
	position token.Position
	message  string
}

type settingsControlOrigin struct {
	control     bool
	textArea    bool
	popup       bool
	selection   bool
	pageFrame   bool
	constructor string
}

type settingsControlInspector struct {
	uiPackages        map[string]bool
	designPackages    map[string]bool
	vars              testenv.Variables
	bindings          map[*types.Var]settingsControlOrigin
	sharedButtonsOnly bool
}

var designSystemControls = map[string]bool{
	"Button": true, "TextButton": true, "Counter": true, "ContextMeter": true, "MessageBubble": true, "InlineIconButton": true, "TextInput": true, "TextArea": true, "ComposerTextArea": true, "Checkbox": true,
	"CheckboxOption": true, "Switch": true, "SearchHeader": true, "SearchInput": true, "SearchField": true,
	"ResourceListRow": true, "RowButton": true, "PromptChoice": true, "WorkspaceCard": true, "WidthGrip": true,
	"ComposerTrigger": true, "ScrollViewport": true, "PageScrollViewport": true,
	"ResultRow": true,
	"Select":    true, "SelectTrigger": true, "SelectButton": true,
	"SelectPopup": true, "SelectItem": true, "StepSlider": true, "HorizontalScrollbar": true,
	"CheckboxSignal": true, "CheckboxOptionSignal": true, "StepSliderSignal": true,
	"HorizontalScrollbarSignal": true, "UnderlineTabsSignal": true, "TextInputSignal": true,
	"TextAreaSignal": true, "ComposerTextAreaSignal": true, "SearchSignalInput": true, "SelectSignal": true,
}

func inspectSettingsControls(filename string, source []byte) ([]settingsControlViolation, error) {
	return inspectSettingsControlsScope(filename, source, false)
}

func inspectSettingsControlsScope(filename string, source []byte, sharedButtonsOnly bool) ([]settingsControlViolation, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, filename, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	inspector := settingsControlInspector{
		uiPackages:        map[string]bool{},
		designPackages:    map[string]bool{},
		vars:              testenv.LocalVariables(files, file),
		bindings:          map[*types.Var]settingsControlOrigin{},
		sharedButtonsOnly: sharedButtonsOnly,
	}
	violations := []settingsControlViolation{}
	for _, imported := range file.Imports {
		path, err := strconv.Unquote(imported.Path.Value)
		if err != nil || (path != "github.com/egoist/mygo/ui" && path != "gcode/internal/designsystem") {
			continue
		}
		name := "ui"
		if path == "gcode/internal/designsystem" {
			name = "designsystem"
		}
		if imported.Name != nil {
			name = imported.Name.Name
		}
		if name == "." {
			violations = append(violations, settingsControlViolation{
				position: files.Position(imported.Pos()),
				message:  "dot-importing UI or design system bypasses the shared-control boundary",
			})
		}
		if path == "gcode/internal/designsystem" {
			inspector.designPackages[name] = true
		} else {
			inspector.uiPackages[name] = true
		}
	}

	// Resolve local aliases to a fixed point, including aliases captured by
	// callbacks. Keep provenance conservatively when a variable is reassigned:
	// a conditional assignment must not hide a control from the gate.
	for changed := true; changed; {
		changed = false
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for index, left := range node.Lhs {
						changed = inspector.bind(left, node.Rhs[index]) || changed
					}
				}
			case *ast.ValueSpec:
				if len(node.Names) == len(node.Values) {
					for index, name := range node.Names {
						changed = inspector.bind(name, node.Values[index]) || changed
					}
				}
			case *ast.CallExpr:
				selector, ok := node.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "Popup" || !inspector.origin(selector.X).selection {
					break
				}
				for _, argument := range node.Args {
					callback, ok := argument.(*ast.FuncLit)
					if !ok || callback.Type.Params == nil || len(callback.Type.Params.List) == 0 {
						continue
					}
					for _, parameter := range callback.Type.Params.List[0].Names {
						changed = inspector.bindOrigin(parameter, settingsControlOrigin{control: true}) || changed
					}
				}
			}
			return true
		})
	}

	wrappedSelectItems := map[*ast.CallExpr]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !inspector.isDesignSystemSelectItem(call.Fun) {
			return true
		}
		for _, argument := range call.Args {
			for {
				parentheses, ok := argument.(*ast.ParenExpr)
				if !ok {
					break
				}
				argument = parentheses.X
			}
			if item, ok := argument.(*ast.CallExpr); ok {
				wrappedSelectItems[item] = true
			}
		}
		return true
	})

	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		function := inspector.origin(call.Fun)
		if function.constructor != "" {
			violations = append(violations, settingsControlViolation{
				position: files.Position(call.Pos()),
				message: fmt.Sprintf(
					"ui.%s must be created through a shared settings control",
					function.constructor,
				),
			})
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		receiver := inspector.origin(selector.X)
		if receiver.selection && selector.Sel.Name == "Item" && !wrappedSelectItems[call] {
			violations = append(violations, settingsControlViolation{
				position: files.Position(call.Pos()),
				message:  "Select.Item must be passed directly to designsystem.SelectItem",
			})
		}
		pageOverride := receiver.pageFrame && settingsPageFrameStyleMethod(selector.Sel.Name)
		if receiver.control && (settingsControlStyleMethod(selector.Sel.Name, receiver.textArea || receiver.popup) || pageOverride) {
			violations = append(violations, settingsControlViolation{
				position: files.Position(selector.Sel.Pos()),
				message: fmt.Sprintf(
					"%s overrides a shared control; define a shared variant instead",
					selector.Sel.Name,
				),
			})
		}
		return true
	})
	sort.Slice(violations, func(left, right int) bool {
		return violations[left].position.Offset < violations[right].position.Offset
	})
	return violations, nil
}

func (inspector *settingsControlInspector) isDesignSystemSelectItem(expression ast.Expr) bool {
	for {
		parentheses, ok := expression.(*ast.ParenExpr)
		if !ok {
			break
		}
		expression = parentheses.X
	}
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "SelectItem" {
		return false
	}
	name, ok := selector.X.(*ast.Ident)
	return ok && inspector.vars[name] == nil && inspector.designPackages[name.Name]
}

func (inspector *settingsControlInspector) bind(left, right ast.Expr) bool {
	return inspector.bindOrigin(left, inspector.origin(right))
}

func (inspector *settingsControlInspector) bindOrigin(left ast.Expr, after settingsControlOrigin) bool {
	ident, _ := left.(*ast.Ident)
	v := inspector.vars[ident]
	if v == nil {
		return false
	}
	before := inspector.bindings[v]
	if before.control && after.control {
		after.textArea = after.textArea && before.textArea
		after.popup = after.popup && before.popup
	} else if before.control {
		after.textArea = before.textArea
		after.popup = before.popup
	}
	after.control = after.control || before.control
	after.selection = after.selection || before.selection
	after.pageFrame = after.pageFrame || before.pageFrame
	if before.constructor != "" {
		after.constructor = before.constructor
	}
	if after == before {
		return false
	}
	inspector.bindings[v] = after
	return true
}

func (inspector *settingsControlInspector) origin(expression ast.Expr) settingsControlOrigin {
	switch expression := expression.(type) {
	case *ast.ParenExpr:
		return inspector.origin(expression.X)
	case *ast.IndexExpr:
		return inspector.origin(expression.X)
	case *ast.IndexListExpr:
		return inspector.origin(expression.X)
	case *ast.Ident:
		if v := inspector.vars[expression]; v != nil {
			return inspector.bindings[v]
		}
		return inspector.sharedOrigin(expression.Name)
	case *ast.SelectorExpr:
		if namespace, ok := expression.X.(*ast.Ident); ok && inspector.vars[namespace] == nil && inspector.designPackages[namespace.Name] {
			if designSystemControls[expression.Sel.Name] {
				return settingsControlOrigin{control: true, textArea: expression.Sel.Name == "TextArea" || expression.Sel.Name == "ComposerTextArea" || expression.Sel.Name == "TextAreaSignal" || expression.Sel.Name == "ComposerTextAreaSignal", popup: expression.Sel.Name == "SelectPopup", selection: expression.Sel.Name == "Select" || expression.Sel.Name == "SelectSignal"}
			}
		}
		if namespace, ok := expression.X.(*ast.Ident); ok &&
			inspector.vars[namespace] == nil && inspector.uiPackages[namespace.Name] {
			if inspector.sharedButtonsOnly && expression.Sel.Name != "Button" && expression.Sel.Name != "PrimaryButton" && expression.Sel.Name != "SearchField" && expression.Sel.Name != "TextInput" && expression.Sel.Name != "TextArea" && expression.Sel.Name != "Checkbox" && expression.Sel.Name != "Switch" && expression.Sel.Name != "Radio" && expression.Sel.Name != "MenuButton" && expression.Sel.Name != "SelectBase" && expression.Sel.Name != "Slider" && expression.Sel.Name != "StepSlider" && expression.Sel.Name != "Toggle" {
				return settingsControlOrigin{}
			}
			switch expression.Sel.Name {
			case "ButtonBase", "Button", "PrimaryButton", "TextInput", "TextInputBase", "SearchField",
				"TextArea", "TextAreaBase", "Checkbox", "CheckboxBase",
				"Switch", "SwitchBase", "Radio", "RadioBase", "MenuButton", "SelectBase",
				"Slider", "StepSlider", "SliderBase", "Toggle", "ToggleBase":
				return settingsControlOrigin{
					control:     true,
					textArea:    strings.HasPrefix(expression.Sel.Name, "TextArea"),
					selection:   expression.Sel.Name == "SelectBase",
					constructor: expression.Sel.Name,
				}
			}
		}
		if shared := inspector.sharedOrigin(expression.Sel.Name); shared.control {
			return shared
		}
		result := inspector.origin(expression.X)
		result.constructor = ""
		return result
	case *ast.CallExpr:
		result := inspector.origin(expression.Fun)
		result.constructor = ""
		return result
	}
	return settingsControlOrigin{}
}

func settingsSharedControlOrigin(name string) settingsControlOrigin {
	if sharedButtonConstructor(name) {
		return settingsControlOrigin{control: true}
	}
	switch name {
	case "settingsPageViewport", "settingsPageContent", "settingsPageHeading":
		return settingsControlOrigin{control: true, pageFrame: true}
	}
	if strings.HasPrefix(name, "control") {
		return settingsControlOrigin{
			control: true,
		}
	}
	return settingsControlOrigin{}
}

func sharedButtonConstructor(name string) bool {
	switch name {
	case "textButton", "compactTextButton", "iconButton", "inlineIconButton",
		"chipDismissButton", "attachmentDismissButton", "disclosureIconButton",
		"windowCloseButton", "updateIconButton", "usageIconButton",
		"controlContextAction", "controlContextCategory", "controlRequestHeader", "controlRequestLine",
		"primaryButton", "secondaryButton", "dangerButton", "buttonWithIcon", "controlSwitch":
		return true
	}
	return false
}

func (inspector *settingsControlInspector) sharedOrigin(name string) settingsControlOrigin {
	if inspector.sharedButtonsOnly && !sharedButtonConstructor(name) {
		return settingsControlOrigin{}
	}
	return settingsSharedControlOrigin(name)
}

func settingsControlStyleMethod(name string, textArea bool) bool {
	for _, prefix := range []string{"Padding", "Border", "Font", "Gap", "Draw"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	switch name {
	case "Height", "HeightPercent", "MinHeight", "MaxHeight":
		return !textArea
	case "Size", "Radius", "Background", "TextColor", "Opacity", "Shadow", "Outline":
		return true
	}
	return false
}

func settingsPageFrameStyleMethod(name string) bool {
	if strings.HasPrefix(name, "Margin") {
		return true
	}
	switch name {
	case "Width", "WidthPercent", "MinWidth", "MaxWidth", "FillWidth", "FillHeight",
		"AlignSelf", "AlignItems", "Justify", "Grow", "Shrink":
		return true
	}
	return false
}

func TestInspectSettingsControls(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		source     string
		violations int
	}{
		{
			name:       "page frame cannot override shared width",
			source:     `func page() { settingsPageContent(c).MaxWidth(1720) }`,
			violations: 1,
		},
		{
			name:       "page frame cannot override shared margin",
			source:     `func page() { frame := settingsPageContent(c); frame.Margin(32) }`,
			violations: 1,
		},
		{
			name:       "page heading cannot override shared typography",
			source:     `func page() { settingsPageHeading(c, "Model settings").FontSize(30) }`,
			violations: 1,
		},
		{
			name:       "slider must use shared constructor",
			source:     `func page() { native.StepSlider(c, &value, 0, 1, .1) }`,
			violations: 1,
		},
		{
			name:       "toggle must use shared constructor",
			source:     `func page() { native.Toggle(c, &value, "Toggle") }`,
			violations: 1,
		},
		{
			name:       "direct constructor with import alias",
			source:     `func page() { native.ButtonBase(c) }`,
			violations: 1,
		},
		{
			name:       "fluent control override",
			source:     `func page() { textButton(c, "Save").FillWidth().Height(48) }`,
			violations: 1,
		},
		{
			name:       "variable override",
			source:     `func page() { b := primaryButton(c, "Save"); b.Background(red) }`,
			violations: 1,
		},
		{
			name:       "variable alias override",
			source:     `func page() { b := iconButton(c, "eye", "Show"); alias := b; alias.Size(40, 40) }`,
			violations: 1,
		},
		{
			name:       "constructor function alias",
			source:     `func page() { constructor := native.TextInput; constructor(c, &value) }`,
			violations: 1,
		},
		{
			name: "constructor alias reassignments terminate",
			source: `func page() {
				constructor := native.TextInput; constructor = native.ButtonBase
				constructor(c)
			}`,
			violations: 1,
		},
		{
			name:       "shared function alias",
			source:     `func page() { constructor := ds.TextInput; b := constructor(c, &value); b.Radius(4) }`,
			violations: 1,
		},
		{
			name:       "selection trigger override",
			source:     `func page() { sel := ds.Select(c, &value); sel.Trigger.Padding(8, 12) }`,
			violations: 1,
		},
		{
			name:       "selection trigger alias override",
			source:     `func page() { sel := ds.Select(c, &value); trigger := sel.Trigger; trigger.FontSize(15) }`,
			violations: 1,
		},
		{
			name: "selection popup parameter style override",
			source: `func page() {
				sel := ds.Select(c, &value)
				sel.Popup(func(panel native.Element) { panel.Padding(8).Background(red) })
			}`,
			violations: 2,
		},
		{
			name: "selection popup parameter alias override",
			source: `func page() {
				sel := ds.Select(c, &value); alias := sel
				alias.Popup(func(panel native.Element) { body := panel; body.Radius(8) })
			}`,
			violations: 1,
		},
		{
			name: "selection item requires shared style",
			source: `func page() {
				sel := ds.Select(c, &value)
				sel.Item("x").Children(draw)
			}`,
			violations: 1,
		},
		{
			name: "shared popup and item helpers are allowed",
			source: `func page() {
				sel := ds.Select(c, &value)
				sel.Popup(func(panel native.Element) {
					ds.SelectPopup(c, panel).Children(func() {
						ds.SelectItem(c, sel.Item("x")).Label("X").Children(draw)
					})
				})
			}`,
		},
		{
			name: "ordinary dialog panel style is not a selection override",
			source: `func page() {
				dialog := native.Dialog(c, &open)
				dialog.Content(func(panel native.Element) { panel.Padding(24).Background(red) })
			}`,
		},
		{
			name:       "callback captured control",
			source:     `func page() { b := controlSwitch(c, &value); callback(func() { b.Draw(draw) }) }`,
			violations: 1,
		},
		{
			name:       "declared then assigned",
			source:     `func page() { var b native.Element; b = secondaryButton(c, "Save"); b.Border(1, red) }`,
			violations: 1,
		},
		{
			name:       "conditional reassignment cannot erase provenance",
			source:     `func page() { b := primaryButton(c, "Save"); if narrow { b = native.Box(c) }; b.Height(48) }`,
			violations: 1,
		},
		{
			name: "layout and behavior are allowed",
			source: `func page() {
				ds.TextInput(c, &value).FillWidth().Grow(1).Width(200).MinWidth(100).MaxWidth(400).Margin(4, 0)
				primaryButton(c, "Save").Label("Save").Disabled(busy).OnClick(save)
				sel := ds.Select(c, &value); sel.Trigger.FillWidth().OnChange(save)
			}`,
		},
		{
			name: "text area height belongs to content layout",
			source: `func page() {
				ds.TextArea(c, &value).FillWidth().Height(200).MinHeight(100).MaxHeight(400)
			}`,
		},
		{
			name:       "base text area height does not add a style violation",
			source:     `func page() { native.TextAreaBase(c, &value).Height(200) }`,
			violations: 1,
		},
		{
			name:       "text area visual style remains shared",
			source:     `func page() { ds.TextArea(c, &value).Radius(4) }`,
			violations: 1,
		},
		{
			name:       "alternate padding and border APIs are not loopholes",
			source:     `func page() { ds.TextInput(c, &value).PaddingX(8).BorderColor(red).DrawOver(draw) }`,
			violations: 3,
		},
		{
			name: "ordinary text and container styles are allowed",
			source: `func page() {
				native.Column(c).Padding(24).Background(red)
				native.Text(c, "Title").FontSize(20).TextColor(red)
				b := native.Box(c); b.Height(30)
			}`,
		},
		{
			name: "shadowed local is not a control",
			source: `func page() {
				b := primaryButton(c, "Save"); b.OnClick(save)
				callback(func() { b := native.Box(c); b.Background(red) })
			}`,
		},
		{
			name: "shadowed package name is not the UI package",
			source: `func page() {
				native := factory; native.ButtonBase(c)
			}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			source := "package example\nimport native \"github.com/egoist/mygo/ui\"\nimport ds \"gcode/internal/designsystem\"\n" + test.source
			violations, err := inspectSettingsControls("settings_example.go", []byte(source))
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) != test.violations {
				t.Fatalf("got %d violations, want %d: %+v", len(violations), test.violations, violations)
			}
		})
	}
}

func TestInspectSettingsControlsSharedButtonsScope(t *testing.T) {
	for _, test := range []struct {
		name   string
		source string
		want   int
	}{
		{"specialized native control", `native.ButtonBase(c).Height(24).Padding(4)`, 0},
		{"raw button", `native.Button(c, "Save")`, 1},
		{"raw primary button", `native.PrimaryButton(c, "Save")`, 1},
		{"raw single-line input", `native.TextInput(c, &value)`, 1},
		{"raw multiline input", `native.TextArea(c, &value)`, 1},
		{"raw checkbox", `native.Checkbox(c, &value, "Option")`, 1},
		{"raw switch", `native.Switch(c, &value)`, 1},
		{"raw radio", `native.Radio(c, &value, "Option")`, 1},
		{"raw menu button", `native.MenuButton(c, "Menu")`, 1},
		{"raw select", `native.SelectBase(c, &value)`, 1},
		{"raw slider", `native.StepSlider(c, &value, 0, 1, .1)`, 1},
		{"raw toggle", `native.Toggle(c, &value, "Toggle")`, 1},
		{"shared icon alias", `b := iconButton(c, "close", "Close"); alias := b; alias.Size(20, 20)`, 1},
		{"shared text constructor alias", `makeButton := textButton; makeButton(c, "Retry").Border(1, red)`, 1},
		{"compact shared control", `compactTextButton(c, "Folder").Padding(4, 6)`, 1},
		{"chip shared control", `chipDismissButton(c, "Close").Size(16, 16)`, 1},
		{"inline shared control", `inlineIconButton(c, "pen", "Edit").TextColor(red)`, 1},
		{"layout and behavior", `attachmentDismissButton(c, "Close").Margin(4).Disabled(true).OnClick(close)`, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := []byte("package example\nimport native \"github.com/egoist/mygo/ui\"\nfunc page() {" + test.source + "}")
			got, err := inspectSettingsControlsScope("chat.go", source, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != test.want {
				t.Fatalf("violations=%v want=%d", got, test.want)
			}
		})
	}
}

func TestInspectSettingsControlsDesignSystemButton(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       int
	}{
		{"direct override", `ds.Button(c, "Save", ds.ButtonPrimary).Background(red)`, 1},
		{"constructor alias", `makeButton := ds.Button; makeButton(c, "Save", ds.ButtonPrimary).Height(20)`, 1},
		{"layout and behavior", `ds.Button(c, "Save", ds.ButtonPrimary).FillWidth().OnClick(save)`, 0},
		{"text button appearance", `ds.TextButton(c, "Save", ds.ButtonPlain).Padding(4)`, 1},
		{"text button layout and behavior", `ds.TextButton(c, "Save", ds.ButtonPlain).FillWidth().OnClick(save)`, 0},
		{"input appearance", `ds.TextInput(c, &value).Padding(4)`, 1},
		{"input alias", `input := ds.TextInput(c, &value); input.Height(20)`, 1},
		{"multiline height", `ds.TextArea(c, &value).Height(100)`, 0},
		{"multiline appearance", `ds.TextArea(c, &value).Radius(4)`, 1},
		{"search input appearance", `ds.SearchInput(c, &value).FontSize(20)`, 1},
		{"search header appearance", `ds.SearchHeader(c, border, ink, body).Padding(4)`, 1},
		{"resource row appearance", `ds.ResourceListRow(c, border).Gap(4)`, 1},
		{"row button appearance", `ds.RowButton(c).Padding(4)`, 1},
		{"prompt choice appearance", `ds.PromptChoice(c, selected).Background(red)`, 1},
		{"composer model trigger appearance", `ds.ComposerTrigger(c, ds.ComposerModelTrigger, active, hover).Padding(4)`, 1},
		{"composer reasoning trigger appearance", `ds.ComposerTrigger(c, ds.ComposerReasoningTrigger, active, hover).Radius(4)`, 1},
		{"result row appearance", `ds.ResultRow(c, ds.CommandPaletteResultRow, 30, selected, selection, hover).Gap(4)`, 1},
		{"checkbox option appearance", `ds.CheckboxOption(c, &value, "Option").Border(1, red)`, 1},
		{"selector trigger appearance", `ds.Select(c, &value).Trigger.Padding(4)`, 1},
		{"selector explicit type argument", `ds.Select[string](c, &value).Trigger.Padding(4)`, 1},
		{"selector explicit type argument list", `ds.Select[string, int](c, &value).Trigger.Padding(4)`, 1},
		{"fake selector wrapper", `SelectItem := func(item any) any { return item }; sel := ds.Select(c, &value); SelectItem(sel.Item("x"))`, 1},
		{"other package selector wrapper", `sel := ds.Select(c, &value); other.SelectItem(sel.Item("x"))`, 1},
		{"popup height is layout", `ds.SelectPopup(c, panel).MaxHeight(300)`, 0},
		{"popup appearance", `ds.SelectPopup(c, panel).Padding(4)`, 1},
		{"slider appearance", `ds.StepSlider(c, &value, 0, 1, .1).Height(10)`, 1},
		{"switch appearance", `ds.Switch(c, &value, "Option", false, changed, appearance).Size(20, 20)`, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := []byte("package example\nimport ds \"gcode/internal/designsystem\"\nfunc page() {" + test.body + "}")
			violations, err := inspectSettingsControlsScope("page.go", source, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) != test.want {
				t.Fatalf("violations=%v want=%d", violations, test.want)
			}
		})
	}
}

func TestSettingsControlsDesignSystemConstructorsAreRegistered(t *testing.T) {
	files, err := filepath.Glob("../designsystem/*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, filename := range files {
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filename, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		uiNames := map[string]bool{}
		for _, imported := range file.Imports {
			path, err := strconv.Unquote(imported.Path.Value)
			if err != nil || path != "github.com/egoist/mygo/ui" {
				continue
			}
			name := "ui"
			if imported.Name != nil {
				name = imported.Name.Name
			}
			if name == "." {
				t.Errorf("%s: dot-importing MyGo UI prevents constructor registration", filename)
			}
			uiNames[name] = true
		}
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || fn.Type.Results == nil {
				continue
			}
			for _, result := range fn.Type.Results.List {
				resultType := result.Type
				if ptr, ok := resultType.(*ast.StarExpr); ok {
					resultType = ptr.X
				}
				if indexed, ok := resultType.(*ast.IndexExpr); ok {
					resultType = indexed.X
				}
				selector, ok := resultType.(*ast.SelectorExpr)
				if !ok || (selector.Sel.Name != "Element" && selector.Sel.Name != "SelectParts" && selector.Sel.Name != "TextInputElement" && selector.Sel.Name != "TextAreaElement") {
					continue
				}
				pkg, ok := selector.X.(*ast.Ident)
				if ok && uiNames[pkg.Name] {
					found[fn.Name.Name] = true
				}
			}
		}
	}
	for name := range found {
		if !designSystemControls[name] {
			t.Errorf("design system constructor %s is not protected by the control gate", name)
		}
	}
	for name := range designSystemControls {
		if !found[name] {
			t.Errorf("control gate registers absent design system constructor %s", name)
		}
	}
}

func TestInspectSettingsControlsRejectsEveryRawConstructor(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"ButtonBase", "Button", "PrimaryButton", "TextInput", "TextInputBase", "SearchField",
		"TextArea", "TextAreaBase", "Checkbox", "CheckboxBase",
		"Switch", "SwitchBase", "Radio", "RadioBase", "MenuButton", "SelectBase",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := fmt.Sprintf(
				"package example\nimport \"github.com/egoist/mygo/ui\"\nfunc page() { ui.%s(c) }",
				name,
			)
			violations, err := inspectSettingsControls("settings_example.go", []byte(source))
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) != 1 || !strings.Contains(violations[0].message, "shared settings control") {
				t.Fatalf("raw constructor was not rejected: %+v", violations)
			}
		})
	}
}

func TestInspectSettingsControlsRejectsDotImport(t *testing.T) {
	t.Parallel()
	source := "package example\nimport . \"github.com/egoist/mygo/ui\"\nfunc page() { Button(c) }"
	violations, err := inspectSettingsControls("settings_example.go", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0].message, "dot-importing") {
		t.Fatalf("dot import was not rejected: %+v", violations)
	}
}

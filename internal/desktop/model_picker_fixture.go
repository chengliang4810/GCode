//go:build uifixture

package desktop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/mock"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// ModelPickerFixture is isolated test scaffolding for the frozen reference's
// compact-picker-fixture. It mounts the production model trigger/popover; it
// owns no alternate model-picker renderer or product entry point.
type ModelPickerFixture struct {
	app          *App
	appearance   string
	header       ui.Handle
	row          ui.Handle
	anchor       ui.Handle
	popup        ui.Handle
	built        ModelPickerFixtureState
	observed     ModelPickerFixtureState
	rendered     ModelPickerFixtureState
	settlePasses int
}

const modelPickerFixtureSettlePassLimit = 8

// ModelPickerFixtureBounds is a committed native layout box in client DIPs.
type ModelPickerFixtureBounds struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// ModelPickerFixtureGeometry contains the actual production control boxes
// and the source fixture scaffold boxes, all measured in the same frame.
type ModelPickerFixtureGeometry struct {
	Header ModelPickerFixtureBounds `json:"header"`
	Row    ModelPickerFixtureBounds `json:"row"`
	Anchor ModelPickerFixtureBounds `json:"anchor"`
	Popup  ModelPickerFixtureBounds `json:"popup"`
}

// Ready reports whether every open-scene box has committed nonempty geometry.
// It makes no assertion about reference parity.
func (g ModelPickerFixtureGeometry) Ready() bool {
	return g.Header.Width > 0 && g.Header.Height > 0 && g.Row.Width > 0 && g.Row.Height > 0 &&
		g.Anchor.Width > 0 && g.Anchor.Height > 0 && g.Popup.Width > 0 && g.Popup.Height > 0
}

type ModelPickerFixtureState struct {
	Appearance       string                     `json:"appearance"`
	Width            float32                    `json:"logicalWidth"`
	Height           float32                    `json:"logicalHeight"`
	ProviderID       string                     `json:"providerId"`
	ModelID          string                     `json:"modelId"`
	Reasoning        string                     `json:"effectiveReasoning"`
	Fast             bool                       `json:"fast"`
	ContextWindow    string                     `json:"contextWindow"`
	PopoverOpen      bool                       `json:"popoverOpen"`
	Surface          string                     `json:"surface"`
	MotionPreference string                     `json:"motionPreference"`
	NativeWindow     bool                       `json:"nativeWindowAttached"`
	OneXOptionText   bool                       `json:"oneXOptionText"`
	Geometry         ModelPickerFixtureGeometry `json:"geometry"`
	GeometryStable   bool                       `json:"geometryStable"`
	LayoutError      string                     `json:"layoutError,omitempty"`
}

func NewModelPickerFixture(appearance string) (*ModelPickerFixture, error) {
	if err := assets.RegisterFonts(); err != nil {
		return nil, err
	}
	backend := &modelPickerFixtureService{state: modelPickerFixtureCatalog()}
	app, err := NewWithOptions(backend, Options{Now: func() time.Time {
		return time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	}})
	if err != nil {
		return nil, err
	}
	fixture := &ModelPickerFixture{app: app}
	if err := fixture.SetScene(appearance); err != nil {
		app.Close()
		return nil, err
	}
	return fixture, nil
}

// SetScene selects controlled fixture state. Call it on the UI thread once a
// native window exists, for example through Window.Update.
func (f *ModelPickerFixture) SetScene(appearance string) error {
	if appearance != "dark" && appearance != "light" {
		return fmt.Errorf("fixture appearance must be dark or light: %q", appearance)
	}
	f.appearance = appearance
	f.app.state.Settings.Appearance.Mode = appearance
	f.app.state.Settings.Appearance.ThemeID = "gcode-" + appearance
	f.app.setModelMenu(true)
	f.app.setEffortMenu(false)
	f.app.modelQuery, f.app.modelProvider = "", ""
	f.app.centralControls().openModelList()
	return nil
}

func (f *ModelPickerFixture) Close() { f.app.Close() }

// UseNativeWindow selects the same display-dependent rendering branches as
// App.Attach without starting the application's subscriptions in this fixture.
// Call it on the UI thread before showing the fixture window.
func (f *ModelPickerFixture) UseNativeWindow(window *mygo.Window) {
	f.app.win = window
}

// State returns plain scene data paired with its committed layout boxes, not
// a newly requested scene awaiting its first frame. Call it on the UI thread.
func (f *ModelPickerFixture) State() ModelPickerFixtureState { return f.rendered }

func (f *ModelPickerFixture) View() {
	c := ui.Current()
	a := f.app
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	// Handles read the committed frame at the start of this build. Pair them
	// with that frame's plain scene state, rather than with the new request.
	observed := f.built
	observed.Geometry = ModelPickerFixtureGeometry{
		Header: modelPickerFixtureBounds(f.header.Bounds()),
		Row:    modelPickerFixtureBounds(f.row.Bounds()),
		Anchor: modelPickerFixtureBounds(f.anchor.Bounds()),
		Popup:  modelPickerFixtureBounds(f.popup.Bounds()),
	}
	stable := observed == f.observed && observed.Geometry.Ready()
	f.observed, f.rendered = observed, observed
	f.rendered.GeometryStable = stable
	a.palette = design.Palette("gcode-"+f.appearance, f.appearance == "dark")
	c.SetTheme(a.palette.UI())
	// TODO(mygo 1.0): c.SetMotionPreferences is not in 1.0's *ui.Context
	// TODO(mygo 1.0): ui.MotionPreferences is not in 1.0: see docs/ui/migration.md
	// TODO(mygo 1.0): ui.MotionReduced is not in 1.0: see docs/ui/migration.md
	c.SetMotionPreferences(&ui.MotionPreferences{Motion: ui.MotionReduced})
	c.DisableAnimations()
	// TODO(mygo 1.0): .Background(a.palette.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	c.Root().Style(style.Background(a.palette.Shell), style.Font("Geist"), style.FontSize(design.UIFontSize), style.TextColor(a.palette.Text))
	design.ApplyReferenceTypography()
	// Same shell as the frozen example: p24, bottom-aligned title and 48px
	// anchor row, gap16. The page header itself uses an additional 8px inset.
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Justify(style.End), style.Gap(16)).Children(func() {
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.Row().Bind(&f.header).Label("Fixture header").Style(style.Width(style.Fill), style.Padding(0, 8), style.Height(26), style.Align(style.Baseline), style.Gap(10)).Children(func() {
			ui.Text("Model picker: "+f.appearance).Style(style.FontSize(design.TextSize(design.TextTitle)), style.FontWeight(500), style.FixedLineHeight(26))
		})
		ui.Row().Bind(&f.row).Label("Fixture trigger row").Style(style.Width(style.Fill), style.Height(48), style.Align(style.Center)).Children(func() {
			// The reference's Pickers root is a min-width-zero flex row. Its
			// only child here is the model chip: fixture access modes are empty.
			ui.Row().Style(style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
				// These are the product elements, including its modelPopover.
				anchor := a.centralControls().modelTrigger(func(popup ui.Element) { popup.Bind(&f.popup) })
				anchor.Bind(&f.anchor)
			})
		})
	})
	controls := a.centralControls()
	model := controls.selectedModel()
	_, _, _, fast := controls.fastModelOption(model)
	contextWindow := ""
	for _, option := range model.Options {
		if option.ID == "contextWindow" {
			contextWindow = controls.modelOptionValue(model, option)
			break
		}
	}
	next := ModelPickerFixtureState{
		Appearance: f.appearance, Width: width, Height: height,
		ProviderID: model.ProviderID,
		ModelID:    a.modelID, Reasoning: a.reasoning, PopoverOpen: a.modelMenuOpen() || a.effortMenuOpen(),
		Fast: fast, ContextWindow: contextWindow,
		Surface: "opaque", MotionPreference: "reduced",
		NativeWindow: a.win != nil, OneXOptionText: a.centralControls().modelOptionPixelSnap(),
	}
	if f.built != next {
		f.settlePasses = 0
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Millisecond)
	} else if next.PopoverOpen && !stable {
		// Popover budgeting reads the preceding anchor. Require two equal
		// committed samples, but stop if a missing box cannot settle.
		if f.settlePasses < modelPickerFixtureSettlePassLimit {
			f.settlePasses++
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(time.Millisecond)
		} else {
			f.rendered.LayoutError = "fixture geometry did not stabilize within 8 extra frames"
		}
	}
	f.built = next
}

func modelPickerFixtureBounds(r ui.Rect) ModelPickerFixtureBounds {
	return ModelPickerFixtureBounds{X: r.X, Y: r.Y, Width: r.W, Height: r.H}
}

func modelPickerFixtureCatalog() contracts.Snapshot {
	settings := mock.DefaultSettings()
	settings.General.Language = "en" // Frozen reference fixture language.
	settings.Appearance.Mode, settings.Appearance.ThemeID = "dark", "gcode-dark"
	settings.Appearance.Surface, settings.Appearance.MotionPreference = "opaque", "reduced"
	settings.ModelPicker = contracts.ModelPickerSettings{
		ProviderID: "codex", Options: map[string]string{},
		Selections: map[string]contracts.ModelSelection{"codex": {ModelID: "gpt-5.4", Reasoning: "High"}},
	}
	return contracts.Snapshot{
		SchemaVersion: contracts.SchemaVersion, Revision: 1, Settings: settings,
		ModelCatalog: contracts.ModelCatalogState{State: contracts.CatalogReady},
		Devices:      []contracts.Device{{ID: "local", Name: "This device", Current: true, Status: "connected"}},
		Providers: []contracts.Provider{{
			ID: "codex", Name: "Codex", Logo: "openai-mark", Status: "connected", Enabled: true,
			Models: []string{"gpt-5.4", "gpt-5.3-codex", "gpt-5.2", "gpt-5.1-codex-mini"},
		}},
		Integrations: contracts.IntegrationState{
			ProvidersState: contracts.LoadReady,
			Providers:      []contracts.ProviderDetails{{ProviderID: "codex", TargetID: "local", Installed: true, Enabled: true}},
		},
		Models: []contracts.Model{
			{ID: "gpt-5.4", ProviderID: "codex", Label: "GPT-5.4", Description: "Best for complex coding and reasoning",
				ReasoningLevels: []string{"Low", "Medium", "High", "X-High"},
				Options: []contracts.ModelOption{
					{ID: "serviceTier", Label: "Service tier", DefaultChoice: "standard", Choices: []string{"standard", "fast"},
						ChoiceLabels: map[string]string{"standard": "Standard", "fast": "Fast"}},
					{ID: "contextWindow", Label: "Context window", DefaultChoice: "standard", Choices: []string{"standard", "1m"},
						ChoiceLabels: map[string]string{"standard": "Standard", "1m": "1M tokens"}},
				}},
			{ID: "gpt-5.3-codex", ProviderID: "codex", Label: "GPT-5.3 Codex", Description: "Optimized for agentic coding"},
			{ID: "gpt-5.2", ProviderID: "codex", Label: "GPT-5.2", Description: "General purpose reasoning"},
			{ID: "gpt-5.1-codex-mini", ProviderID: "codex", Label: "GPT-5.1 Codex Mini", Description: "Fast, efficient coding"},
		},
		Messages: map[string][]contracts.Message{},
	}
}

// The fixture's typed backend is in-memory only. It accepts the product
// settings mutation path so option interactions retain real state.
type modelPickerFixtureService struct {
	mu     sync.Mutex
	state  contracts.Snapshot
	closed bool
}

var _ contracts.Service = (*modelPickerFixtureService)(nil)

func (s *modelPickerFixtureService) Bootstrap(ctx context.Context) (contracts.Snapshot, error) {
	return s.Snapshot(ctx)
}

func (s *modelPickerFixtureService) Snapshot(ctx context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return contracts.Snapshot{}, err
	}
	if s.closed {
		return contracts.Snapshot{}, errors.New("fixture backend is closed")
	}
	return contracts.CloneSnapshot(contracts.SessionProjection(s.state, sessionIDs)), nil
}

func (s *modelPickerFixtureService) Execute(ctx context.Context, command contracts.Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.closed {
		return errors.New("fixture backend is closed")
	}
	if command.Kind != "settings.update" || command.Settings == nil {
		return fmt.Errorf("unsupported fixture command: %s", command.Kind)
	}
	s.state.Settings = *command.Clone().Settings
	s.state.Revision++
	return nil
}

func (s *modelPickerFixtureService) Subscribe(ctx context.Context, sessionIDs ...string) (<-chan contracts.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, err := s.Snapshot(ctx, sessionIDs...)
	if err != nil {
		return nil, err
	}
	events := make(chan contracts.Event, 1)
	events <- contracts.Event{Kind: "snapshot", Revision: snapshot.Revision, Snapshot: &snapshot}
	close(events)
	return events, nil
}

func (s *modelPickerFixtureService) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

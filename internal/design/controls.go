package design

import (
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ComposerRadius(hero bool) float32 {
	if hero {
		return 20
	}
	return 16
}

// AttachedPanels keeps the goal and todo trays in one composer surface stack.
type AttachedPanelTokens struct {
	Inset, Overlap, Height, Radius, HeaderPadding, Gap float32
	RowPaddingX, RowPaddingY, RowMinHeight, GlyphSize  float32
	MiniCellSize                                       float32
}

func AttachedPanels() AttachedPanelTokens {
	return AttachedPanelTokens{
		Inset: 12, Overlap: 12, Height: 38, Radius: 16, HeaderPadding: 10, Gap: 6,
		RowPaddingX: 8, RowPaddingY: 4, RowMinHeight: 28, GlyphSize: 14,
		MiniCellSize: 2.5,
	}
}

// ControlTokens is the single source of dimensions for shared desktop controls.
// Width belongs to the page layout; single-line height and internal spacing do
// not. Geometry stays in logical pixels; text uses the interface font tokens.
// Text-bearing controls grow vertically only when their content needs it.
type ControlTokens struct {
	FontSize, BorderWidth                                      float32
	ButtonHeight, ButtonRadius, ButtonPaddingX, ButtonPaddingY float32
	ButtonGap, IconButtonSize, IconSize                        float32
	InlineIconButtonSize, UserMessageActionIconSize            float32
	ChipDismissSize, AttachmentDismissSize                     float32
	DisclosureWidth, DisclosureHeight, CompactButtonPaddingX   float32
	ComposerTargetIconSize, ComposerTargetGap                  float32
	ComposerTargetPaddingX, ComposerTargetPaddingY             float32
	ComposerTargetRadius                                       float32
	ComposerFooterHeight, ComposerFooterPaddingX               float32
	ComposerFooterGap, ComposerFooterIconSize                  float32
	ComposerFooterCheckboxRadius                               float32
	InputHeight, InputRadius, InputPaddingX, InputPaddingY     float32
	SelectMinWidth, PopupPadding, PopupRadius                  float32
	OptionPaddingX, OptionPaddingY, OptionRadius               float32
	SwitchWidth, SwitchHeight                                  float32
	CheckboxSize, CheckboxRadius                               float32
	SliderHeight                                               float32
	ScrollbarHeight, ScrollbarMinThumb                         float32
	NavigationHeight, NavigationPaddingX, NavigationGap        float32
	TileRadius, TilePadding, SwatchSize                        float32
	GradientSwatchWidth, GradientSwatchHeight                  float32
	// IndicatorSize is the square slot of an activity indicator, in the
	// transcript's working rows and in the settings preview alike.
	IndicatorSize                                  float32
	ReorderIndicatorWidth                          float32
	ResourceIconSize, BadgePaddingX, BadgePaddingY float32
	ResourceCardPadding, ResourceCardRadius        float32
	ResourceCardGap                                float32
}

// Controls defines shared component geometry. Change it here rather than in a
// page. Theme colors continue to come from Tokens.UI and the selected palette.
func Controls() ControlTokens {
	const (
		popupRadius  float32 = 12
		popupPadding float32 = 4
	)
	return ControlTokens{
		FontSize: TextBase, BorderWidth: 1,
		// One button height for every text-bearing control, rounded onto the
		// 4px geometry grid. A 14px label needs 1.5 line boxes plus the two
		// 4px paddings (29px), so 28 is the wrong side to round to: it would
		// sit below the content it must hold. The value therefore rounds up,
		// 28.8 → 32, which also matches InputHeight so a button and a field
		// next to it share one line. Small interface fonts still fit inside
		// it, and controlButton keeps its max() so nothing clips.
		ButtonHeight: 32, ButtonRadius: 8, ButtonPaddingX: 8, ButtonPaddingY: 4,
		ButtonGap: 6, IconButtonSize: 28, IconSize: 16,
		InlineIconButtonSize:      24,
		UserMessageActionIconSize: 14,
		ChipDismissSize:           16, AttachmentDismissSize: 20,
		DisclosureWidth: 20, DisclosureHeight: 16, CompactButtonPaddingX: 6,
		ComposerTargetIconSize: 12, ComposerTargetGap: 5,
		ComposerTargetPaddingX: 4, ComposerTargetPaddingY: 3, ComposerTargetRadius: 5,
		ComposerFooterHeight: 20, ComposerFooterPaddingX: 8,
		ComposerFooterGap: 6, ComposerFooterIconSize: 12, ComposerFooterCheckboxRadius: 3,
		InputHeight: 32, InputRadius: 8, InputPaddingX: 10, InputPaddingY: 6,
		SelectMinWidth: 124, PopupPadding: popupPadding, PopupRadius: popupRadius,
		// An option is the popup's inner row, so its corners stay concentric
		// with the popup's: the outer radius minus the popup's padding,
		// 12 − 4 = 8.
		OptionPaddingX: 10, OptionPaddingY: 7, OptionRadius: popupRadius - popupPadding,
		// The switch track and thumb keep their 1.6 ratio; both sides sit on the
		// 4px grid so the control lines up with buttons and fields.
		SwitchWidth: 44, SwitchHeight: 28,
		CheckboxSize: 16, CheckboxRadius: 4,
		SliderHeight:    28,
		ScrollbarHeight: 16, ScrollbarMinThumb: 24,
		NavigationHeight: 30, NavigationPaddingX: 10, NavigationGap: 10,
		TileRadius: 8, TilePadding: 10, SwatchSize: 20,
		GradientSwatchWidth: 24, GradientSwatchHeight: 12,
		IndicatorSize:         12,
		ReorderIndicatorWidth: 2,
		ResourceIconSize:      36, BadgePaddingX: 6, BadgePaddingY: 2,
		ResourceCardPadding: 16, ResourceCardRadius: 12, ResourceCardGap: 12,
	}
}

// SearchHeaderTokens describes the search row in palette-style dialogs.
type SearchHeaderTokens struct {
	Height, PaddingX, PaddingY, Gap, IconSize, BorderWidth float32
}

func SearchHeader() SearchHeaderTokens {
	return SearchHeaderTokens{Height: 44, PaddingX: 16, PaddingY: 8, Gap: 10, IconSize: 16, BorderWidth: 1}
}

// ResourceListRowTokens describes rows in the settings resource lists.
type ResourceListRowTokens struct {
	PaddingX, PaddingY, Gap, BorderWidth float32
}

func ResourceListRow() ResourceListRowTokens {
	return ResourceListRowTokens{PaddingX: 4, PaddingY: 10, Gap: 8, BorderWidth: 1}
}

// ComposerTriggerTokens keeps the model and reasoning trigger variants on
// their existing compact geometry while leaving labels and actions to callers.
type ComposerTriggerTokens struct {
	PaddingX, PaddingY, Radius, MinWidth                     float32
	ModelMaxWidth, ReasoningMaxWidth, ModelGap, ReasoningGap float32
	ModelShrink, ReasoningShrink                             float32
	ModelFontWeight                                          int
	ModelSlotWidth, ReasoningSlotWidth, DictationSlotWidth   float32
}

func ComposerTrigger() ComposerTriggerTokens {
	return ComposerTriggerTokens{
		PaddingX: 6, PaddingY: 0, Radius: 8, MinWidth: 24,
		ModelMaxWidth: 248, ReasoningMaxWidth: 100,
		ModelGap: 6, ReasoningGap: 4, ModelShrink: 1, ReasoningShrink: 0,
		ModelFontWeight: 500,
		// These slots keep the compact action rail stable when a session changes
		// its model, reasoning availability, or Windows dictation state.
		ModelSlotWidth: 248, ReasoningSlotWidth: 100, DictationSlotWidth: 28,
	}
}

// ResultRowTokens describes the shared result-list row geometry. Command
// palette rows use a smaller concentric radius than project picker rows.
type ResultRowTokens struct {
	Height, PaddingX, PaddingY, Gap, CommandRadius, ProjectRadius float32
}

func ResultRow() ResultRowTokens {
	return ResultRowTokens{Height: 30, PaddingX: 8, PaddingY: 4, Gap: 8, CommandRadius: 8, ProjectRadius: 10}
}

// Metrics keeps conversation and reply readings on the same shared control.
type MetricsTokens struct {
	Height, PaddingX, PaddingY, Gap, IconSize, Radius float32
	PanelWidth, PanelMaxHeight, PanelPadding, RowGap  float32
}

func Metrics() MetricsTokens {
	return MetricsTokens{
		Height: 24, PaddingX: 6, PaddingY: 2, Gap: 5, IconSize: 14, Radius: 6,
		PanelWidth: 340, PanelMaxHeight: 480, PanelPadding: 10, RowGap: 10,
	}
}

// MessageRailTokens keeps the conversation outline's compact navigation and
// preview geometry together with the other shared controls.
type MessageRailTokens struct {
	MinContainerWidth, Left, Width, VerticalMargin          float32
	SlotHeight, MarkWidth, HoverWidth, MarkHeight           float32
	PreviewWidth, PreviewGap, PreviewPadding, PreviewRadius float32
	MaxMarks                                                int
}

func MessageRail() MessageRailTokens {
	return MessageRailTokens{
		MinContainerWidth: 768, Left: 16, Width: 26, VerticalMargin: 24,
		SlotHeight: 13, MarkWidth: 12, HoverWidth: 20, MarkHeight: 2,
		PreviewWidth: 280, PreviewGap: 6, PreviewPadding: 12, PreviewRadius: 12,
		MaxMarks: 12,
	}
}

// SidebarTokens follows the reference sidebar's navigation/list hierarchy.
// Geometry stays independent of the interface font; rows grow for large text.
type SidebarTokens struct {
	PaddingX, NavigationPaddingY         float32
	RowHeight, HeaderHeight, RowPaddingX float32
	RowRadius, RowGap, IconSize          float32
	FooterGap                            float32
	ConversationLeadingWidth             float32
	ConversationTrailingWidth            float32
	ChildInset, ConversationTextInset    float32
	PageSize                             int
}

// The conversation row's two fixed slots. The leading slot holds the status
// glyph and stays one icon box wide so titles share one column; it is not the
// width of the harness glyph that used to sit there. The trailing slot holds
// the relative time and, while hovered, the archive control, so its minimum is
// that control rather than an arbitrary wider number.
func Sidebar() SidebarTokens {
	// A conversation row shares the project/navigation padding and leading
	// icon slot, then an 8px gap before the title. Everything that has to line up with that title
	// (Show more, the empty state) is padded by the same sum, so it is derived
	// here instead of being restated as a second magic number.
	const conversationRowPaddingX = 10
	const conversationGap = 8
	controls := Controls()
	leading := controls.IconSize
	return SidebarTokens{
		PaddingX: 8, NavigationPaddingY: 0,
		RowHeight: 32, HeaderHeight: 28, RowPaddingX: conversationRowPaddingX,
		RowRadius: 8, RowGap: 2, IconSize: 16, ConversationLeadingWidth: leading,
		FooterGap:                 8,
		ConversationTrailingWidth: controls.InlineIconButtonSize,
		ChildInset:                8, ConversationTextInset: conversationRowPaddingX + leading + conversationGap,
		PageSize: 5,
	}
}

// SemanticTones carries the muted companions of the semantic colors: the
// theme's own fainter tone for a status, so a faint surface comes from the
// palette instead of an alpha overlay on an arbitrary one.
type SemanticTones struct {
	Danger, Warning, Success                s.Color
	DangerMuted, WarningMuted, SuccessMuted s.Color
}

// semanticToneKey identifies the catalog variant a theme came from.
type semanticToneKey struct {
	danger, warning, success s.Color
}

// semanticToneIndex maps a theme's semantic colors to the catalog's muted
// tones. The native theme carries the base colors only, so the muted tones
// are looked up by the semantic roles the theme exposes: two variants that
// share one base color but not one muted tone differ in the other roles.
var semanticToneIndex = sync.OnceValue(func() map[semanticToneKey]SemanticTones {
	load()
	index := make(map[semanticToneKey]SemanticTones, len(variants))
	for _, variant := range variants {
		tones := Palette(variant.ID, variant.Appearance == "dark")
		key := semanticToneKey{danger: tones.Danger, warning: tones.Warning, success: tones.Success}
		index[key] = SemanticTones{
			Danger: tones.Danger, Warning: tones.Warning, Success: tones.Success,
			DangerMuted: tones.DangerMuted, WarningMuted: tones.WarningMuted, SuccessMuted: tones.SuccessMuted,
		}
	}
	return index
})

// SemanticTonesFor resolves the muted companions of the semantic colors for
// the running theme. A theme outside the catalog keeps the
// base colors, so no surface depends on a tone the theme does not own.
func SemanticTonesFor(theme *ui.Theme) SemanticTones {
	if theme == nil {
		return SemanticTones{}
	}
	key := semanticToneKey{danger: theme.Danger, warning: theme.Warning, success: theme.Success}
	if tones, ok := semanticToneIndex()[key]; ok {
		return tones
	}
	return SemanticTones{
		Danger: theme.Danger, Warning: theme.Warning, Success: theme.Success,
		DangerMuted: theme.Danger, WarningMuted: theme.Warning, SuccessMuted: theme.Success,
	}
}

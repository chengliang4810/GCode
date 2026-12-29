package worklayout

// PayloadKind is a typed drag payload (section 7). One resolver serves every
// drag source: the kind says what the pointer carries, the zone says where it
// hangs over a leaf, and Resolve turns the pair into an Intent.
type PayloadKind int

const (
	// PayloadSession is a sidebar session row that has no leaf yet.
	PayloadSession PayloadKind = iota
	// PayloadFile is a project file or directory.
	PayloadFile
	// PayloadQuote carries an explicit excerpt from a workspace surface.
	PayloadQuote
	// PayloadMessage is one transcript entry.
	PayloadMessage
	// PayloadTerminal is a workspace terminal tab or the terminal entry point.
	PayloadTerminal
	// PayloadWorkspace is a workspace tab that is not a terminal: files,
	// changes, history, a file editor or another workspace surface. Dragging
	// it to an edge pulls the surface out into its own workspace leaf.
	PayloadWorkspace
	// PayloadPaneHeader is a leaf's own header, dragged to move that leaf.
	PayloadPaneHeader
	// PayloadForeignFile is an OS file dragged in from outside the project.
	PayloadForeignFile
	// PayloadPromptItem is a skill, command, team or MCP entry: the existing
	// "@" items.
	PayloadPromptItem
)

// Payload is a drag payload without its rendered shape.
type Payload struct {
	Kind PayloadKind
	// Pane is the leaf that owns the payload: it is required for an opened
	// session and for a pane header, and empty for everything else.
	Pane PaneID
	// Open reports that the dragged session already has a leaf somewhere.
	Open bool
}

// Target is the leaf under the pointer.
type Target struct {
	Pane PaneID
	Kind PaneKind
}

// IntentKind is what a drop would do (section 7).
type IntentKind int

const (
	// IntentNone is "no action": either the drop bounced or it is disabled.
	IntentNone IntentKind = iota
	// IntentReference inserts a reference chip into Target.
	IntentReference
	// IntentSplit creates a new Pane leaf on Side of the target leaf.
	IntentSplit
	// IntentMove moves the Source leaf to Side of the target leaf. The caller
	// closes the source first and then splits the target, so the moved pane
	// never appears twice.
	IntentMove
	// IntentReorder inserts a pane at the target's position without resizing slots.
	IntentReorder
)

// Intent is one resolver decision. Fields are meaningful per Kind:
//
//	IntentReference: Target
//	IntentSplit:     Side, Pane
//	IntentMove:      Side, Source
//	IntentReorder:   Source, Target
//	IntentNone:      nothing
type Intent struct {
	Kind   IntentKind
	Target PaneID
	Side   Side
	Pane   PaneKind
	Source PaneID
}

// Resolve maps a payload and a drop zone over a leaf to an intent (section 7).
//
// A session leaf is the only kind with a composer, so only it accepts a
// reference; every kind accepts a split, because the new pane sits next to it.
// Whether the split actually fits is SplitAt's decision: an IntentSplit whose
// SplitAt returns false is the documented "disabled but visible" band.
//
// A session can reference a different conversation even if both are open.
// Dropping on its own pane never moves or references it.
func Resolve(payload Payload, zone Zone, target Target) Intent {
	side, band := zone.Side()
	source := payload.Pane
	moving := source != "" && source != target.Pane
	switch payload.Kind {
	case PayloadSession:
		if payload.Open {
			if !moving {
				return Intent{Kind: IntentNone}
			}
			if !band {
				return reference(target)
			}
			return Intent{Kind: IntentMove, Side: side, Source: source}
		}
		if band {
			return Intent{Kind: IntentSplit, Side: side, Pane: PaneKindSession}
		}
		return reference(target)
	case PayloadTerminal:
		if !band {
			return Intent{Kind: IntentNone}
		}
		return Intent{Kind: IntentSplit, Side: side, Pane: PaneKindTerminal}
	case PayloadWorkspace:
		if !band {
			return Intent{Kind: IntentNone}
		}
		return Intent{Kind: IntentSplit, Side: side, Pane: PaneKindWorkspace}
	case PayloadPaneHeader:
		if !moving {
			return Intent{Kind: IntentNone}
		}
		if !band {
			return Intent{Kind: IntentReorder, Source: source, Target: target.Pane}
		}
		return Intent{Kind: IntentMove, Side: side, Source: source}
	case PayloadFile, PayloadQuote:
		return reference(target)
	case PayloadMessage, PayloadForeignFile, PayloadPromptItem:
		if band {
			return Intent{Kind: IntentNone}
		}
		return reference(target)
	}
	return Intent{Kind: IntentNone}
}

func reference(target Target) Intent {
	if target.Kind != PaneKindSession {
		return Intent{Kind: IntentNone}
	}
	return Intent{Kind: IntentReference, Target: target.Pane}
}

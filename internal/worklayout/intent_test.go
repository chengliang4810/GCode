package worklayout

import "testing"

func noIntent() Intent { return Intent{Kind: IntentNone} }

func refTo(target PaneID) Intent { return Intent{Kind: IntentReference, Target: target} }

func splitOn(side Side, pane PaneKind) Intent {
	return Intent{Kind: IntentSplit, Side: side, Pane: pane}
}

func moveTo(side Side, source PaneID) Intent {
	return Intent{Kind: IntentMove, Side: side, Source: source}
}

// matrixZones is the zone order used by every row of the payload matrix, so a
// missing case shows up as a wrong slice instead of a skipped branch.
var matrixZones = []Zone{ZoneCenter, ZoneLeft, ZoneRight, ZoneTop, ZoneBottom}

func TestResolvePayloadAndZoneMatrix(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload Payload
		want    [5]Intent
	}{
		{
			name:    "a closed sidebar session references in the center and splits on a band",
			payload: Payload{Kind: PayloadSession},
			want: [5]Intent{
				refTo("s1"),
				splitOn(SideLeft, PaneKindSession),
				splitOn(SideRight, PaneKindSession),
				splitOn(SideTop, PaneKindSession),
				splitOn(SideBottom, PaneKindSession),
			},
		},
		{
			name:    "an opened session moves its leaf and never references itself",
			payload: Payload{Kind: PayloadSession, Pane: "s2", Open: true},
			want: [5]Intent{
				refTo("s1"),
				moveTo(SideLeft, "s2"),
				moveTo(SideRight, "s2"),
				moveTo(SideTop, "s2"),
				moveTo(SideBottom, "s2"),
			},
		},
		{
			name:    "an opened session without its leaf cannot move",
			payload: Payload{Kind: PayloadSession, Open: true},
			want:    [5]Intent{}, // every zone is a no-op
		},
		{
			name:    "a file references anywhere in a conversation",
			payload: Payload{Kind: PayloadFile},
			want:    [5]Intent{refTo("s1"), refTo("s1"), refTo("s1"), refTo("s1"), refTo("s1")},
		},
		{
			name:    "a message entry references in the center and is disabled on a band",
			payload: Payload{Kind: PayloadMessage},
			want:    [5]Intent{refTo("s1")},
		},
		{
			name:    "an OS file attaches in the center and is disabled on a band",
			payload: Payload{Kind: PayloadForeignFile},
			want:    [5]Intent{refTo("s1")},
		},
		{
			name:    "a prompt item references in the center and is disabled on a band",
			payload: Payload{Kind: PayloadPromptItem},
			want:    [5]Intent{refTo("s1")},
		},
		{
			name:    "a terminal splits and is disabled in the center",
			payload: Payload{Kind: PayloadTerminal},
			want: [5]Intent{
				noIntent(),
				splitOn(SideLeft, PaneKindTerminal),
				splitOn(SideRight, PaneKindTerminal),
				splitOn(SideTop, PaneKindTerminal),
				splitOn(SideBottom, PaneKindTerminal),
			},
		},
		{
			name:    "a pane header reorders in the center and splits at edges",
			payload: Payload{Kind: PayloadPaneHeader, Pane: "s9"},
			want: [5]Intent{
				{Kind: IntentReorder, Source: "s9", Target: "s1"},
				moveTo(SideLeft, "s9"),
				moveTo(SideRight, "s9"),
				moveTo(SideTop, "s9"),
				moveTo(SideBottom, "s9"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A terminal or workspace leaf has no composer, so only a split or a
			// move survives; every reference row becomes a disabled drop.
			for _, kind := range []PaneKind{PaneKindSession, PaneKindTerminal, PaneKindWorkspace} {
				leafTarget := Target{Pane: "s1", Kind: kind}
				for i, zone := range matrixZones {
					want := tc.want[i]
					if want.Kind == IntentReference && kind != PaneKindSession {
						want = noIntent()
					}
					if got := Resolve(tc.payload, zone, leafTarget); got != want {
						t.Fatalf("%v on %v in leaf kind %v = %+v, want %+v", tc.payload.Kind, zone, kind, got, want)
					}
				}
			}
		})
	}
}

func TestResolveNeverMovesALeafOntoItself(t *testing.T) {
	same := Target{Pane: "s2", Kind: PaneKindSession}
	for _, payload := range []Payload{
		{Kind: PayloadSession, Pane: "s2", Open: true},
		{Kind: PayloadPaneHeader, Pane: "s2"},
	} {
		for _, zone := range matrixZones {
			if got := Resolve(payload, zone, same); got != (Intent{Kind: IntentNone}) {
				t.Fatalf("%v on %v over its own leaf = %+v, want none", payload.Kind, zone, got)
			}
		}
	}
}

func TestResolveWithoutASourcePaneDoesNothing(t *testing.T) {
	target := Target{Pane: "s1", Kind: PaneKindSession}
	for _, payload := range []Payload{
		{Kind: PayloadPaneHeader},
		{Kind: PayloadPaneHeader, Pane: ""},
	} {
		for _, zone := range []Zone{ZoneLeft, ZoneRight, ZoneTop, ZoneBottom} {
			if got := Resolve(payload, zone, target); got != (Intent{Kind: IntentNone}) {
				t.Fatalf("%v without a leaf on %v = %+v, want none", payload.Kind, zone, got)
			}
		}
	}
}

func TestSplitIntentMustFitTheTargetLeaf(t *testing.T) {
	for _, payload := range []Payload{{Kind: PayloadSession}, {Kind: PayloadTerminal}} {
		for _, zone := range []Zone{ZoneLeft, ZoneRight, ZoneTop, ZoneBottom} {
			intent := Resolve(payload, zone, Target{Pane: "a", Kind: PaneKindSession})
			if intent.Kind != IntentSplit {
				t.Fatalf("%v on %v = %+v, want a split", payload.Kind, zone, intent)
			}
			for _, tc := range []struct {
				name string
				area Rect
				want bool
			}{
				{name: "a roomy leaf accepts the split", area: Rect{W: 1200, H: 800}, want: true},
				{name: "a leaf below twice the minimum is disabled", area: Rect{W: 700, H: 500}, want: false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					c := DefaultConstraints()
					c.Area = tc.area
					_, _, ok := SplitAt(leafNode("a", PaneKindSession), "a", intent.Side,
						Leaf{Kind: intent.Pane, ID: "n"}, c)
					if ok != tc.want {
						t.Fatalf("SplitAt() ok = %v, want %v", ok, tc.want)
					}
				})
			}
		}
	}
}

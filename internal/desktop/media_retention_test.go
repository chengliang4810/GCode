package desktop

import (
	"testing"

	"gcode/internal/contracts"
)

func TestRetainingLeafReleasesImagesNoLongerShown(t *testing.T) {
	resetMediaHoldings()
	resetMediaCache()
	t.Cleanup(func() {
		resetMediaHoldings()
		resetMediaCache()
	})
	first := "asset://screenshots/first.png"
	second := "asset://screenshots/second.png"
	storeMedia(first, media{bytes: 1})
	storeMedia(second, media{bytes: 1})
	retainMedia("conversation-1", []string{first, second})
	retainMedia("conversation-2", []string{first})

	// conversation-1 shows only the second image now: the first stays only
	// because conversation-2 still shows it, while a dropped image with no
	// other leaf is released at once.
	retainMedia("conversation-1", []string{second})
	if !hasMedia(first) || !hasMedia(second) {
		t.Fatal("an image another leaf still shows was dropped")
	}
	releaseMedia("conversation-2")
	if hasMedia(first) || mediaRetainedBy(first) {
		t.Fatal("an image no leaf shows stayed cached or retained")
	}
	if !hasMedia(second) || !mediaRetainedBy(second) {
		t.Fatal("an image still shown was dropped")
	}

	// Leaving for the new-conversation canvas shows no images: the previous
	// conversation's picture is released.
	a := &App{state: contracts.Snapshot{Messages: map[string][]contracts.Message{}}}
	a.retainPaneMedia("conversation-1", "")
	if hasMedia(second) || mediaRetainedBy(second) {
		t.Fatal("switching to the empty canvas kept an earlier image")
	}
}

func TestVisibleMediaRefsFollowDisplayedConversationsAndQueue(t *testing.T) {
	shownRef := "asset://screenshots/shown.png"
	hiddenRef := "asset://screenshots/hidden.png"
	splitRef := "asset://screenshots/split.png"
	queuedShown := "asset://screenshots/queued-shown.png"
	queuedHidden := "asset://screenshots/queued-hidden.png"
	attachment := func(ref string) contracts.Attachment {
		return contracts.Attachment{MIME: "image/png", AssetRef: ref}
	}
	messages := func(ref string) []contracts.Message {
		item := attachment(ref)
		return []contracts.Message{{Blocks: []contracts.Block{{Kind: "attachment", Attachment: &item}}}}
	}
	snapshot := contracts.Snapshot{
		Messages: map[string][]contracts.Message{
			"shown":  messages(shownRef),
			"hidden": messages(hiddenRef),
			"split":  messages(splitRef),
		},
		Queue: []contracts.QueuedMessage{
			{SessionID: "shown", Attachments: []contracts.Attachment{attachment(queuedShown)}},
			{SessionID: "hidden", Attachments: []contracts.Attachment{attachment(queuedHidden)}},
		},
	}
	a := &App{sessionID: "shown"}
	refs := a.visibleMediaRefs(snapshot)
	seen := map[string]bool{}
	for _, ref := range refs {
		seen[ref] = true
	}
	if len(refs) != 2 || !seen[shownRef] || !seen[queuedShown] {
		t.Fatalf("visible prefetch refs = %v, want shown conversation and its queue", refs)
	}
	a.panes = newPaneRegion("shown")
	a.panes.sessions["conversation-2"] = "split"
	refs = a.visibleMediaRefs(snapshot)
	seen = map[string]bool{}
	for _, ref := range refs {
		seen[ref] = true
	}
	if len(refs) != 3 || !seen[splitRef] || !seen[shownRef] || !seen[queuedShown] {
		t.Fatalf("split pane prefetch refs = %v, want both displayed conversations", refs)
	}
}

func TestPaneMediaFollowsTheConversationShown(t *testing.T) {
	resetMediaHoldings()
	resetMediaCache()
	t.Cleanup(func() {
		resetMediaHoldings()
		resetMediaCache()
	})
	first := "asset://screenshots/one.png"
	second := "asset://screenshots/two.png"
	storeMedia(first, media{bytes: 1})
	storeMedia(second, media{bytes: 1})
	a := &App{state: contracts.Snapshot{Messages: map[string][]contracts.Message{
		"one": {{Blocks: []contracts.Block{{Kind: "attachment", Attachment: &contracts.Attachment{AssetRef: first}}}}},
		"two": {{Blocks: []contracts.Block{{Kind: "attachment", Attachment: &contracts.Attachment{AssetRef: second}}}}},
	}}}
	a.retainPaneMedia("conversation-1", "one")
	if !hasMedia(first) || !mediaRetainedBy(first) {
		t.Fatal("the shown conversation's image was not retained")
	}
	a.retainPaneMedia("conversation-1", "two")
	if hasMedia(first) || mediaRetainedBy(first) {
		t.Fatal("switching conversations kept the previous conversation's image")
	}
	if !hasMedia(second) || !mediaRetainedBy(second) {
		t.Fatal("the newly shown conversation's image was not retained")
	}
}

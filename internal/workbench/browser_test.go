package workbench

import "testing"

func TestBrowserAddressFollowsPageAndPreservesDraft(t *testing.T) {
	s := linkWorkspace(t)
	const initial = "http://localhost:3333/"
	s.OpenBrowser(initial)
	b := s.browsers[s.tabs[s.active].id]

	b.syncPageURL(initial + "#alerts")
	if b.address != initial+"#alerts" || b.data.URL != b.address {
		t.Fatalf("address=%q current page=%q", b.address, b.data.URL)
	}

	const draft = "localhost:3333/#/settings"
	b.address = draft
	b.syncPageURL(initial + "#history")
	if b.address != draft || b.data.URL != initial+"#history" {
		t.Fatalf("address=%q current page=%q", b.address, b.data.URL)
	}
}

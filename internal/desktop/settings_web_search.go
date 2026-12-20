package desktop

import (
	"crypto/rand"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

type webSearchEditor struct {
	open       *ui.Signal[bool]
	draft      contracts.WebSearchSettings
	clearToken bool
	requestID  string
}

func (a *App) webSearchSettings() {
	s := &a.capabilityUI
	form := &s.search
	search := &a.state.Settings.General.WebSearch
	open := resourceEditorVisibility(&form.open)
	a.settingsRowWithDescription("web-search", tr("Web search"), func() string {
		s.editorChanges().Get()
		return search.Address()
	}, func() {
		textButton(tr("Configure")).Key("web-search-edit").Label(tr("Configure web search")).OnClick(func() {
			form.draft = *search
			form.clearToken = false
			s.setEditorError("")
			open.Set(true)
		})
		a.settingsToggle("Web search", &search.Enabled)
	})
	busy := func() bool { return form.requestID != "" }
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible && !busy() {
			form.draft = contracts.WebSearchSettings{}
		}
	})
	a.resourceEditor("web-search-editor", func() string { return tr("Web search") }, open, busy, func() {
		clearError := func() {
			if s.editorError != "" {
				s.setEditorError("")
			}
		}
		ui.Text(tr("Search service URL"))
		address := designsystem.TextInput(&form.draft.Endpoint).Placeholder(contracts.DefaultWebSearchEndpoint).OnChange(clearError)
		address.Element.Key("web-search-endpoint").Label(tr("Search service URL"))
		ui.Text(tr("Search token (optional)"))
		token := designsystem.TextInput(&form.draft.Token).Password(true).OnChange(clearError)
		token.Element.Key("web-search-token").Label(tr("Search token (optional)"))
		if form.draft.HasToken {
			token.Placeholder(tr("Leave blank to keep the token for this address"))
			designsystem.Checkbox(&form.clearToken, tr("Clear saved search token")).Key("web-search-clear-token").OnChange(clearError)
		}
	}, func() {
		next := form.draft
		next.Token = strings.TrimSpace(next.Token)
		next.Endpoint = strings.TrimSpace(next.Endpoint)
		if err := next.Validate(); err != nil {
			s.setEditorError(tr(err.Error()))
			return
		}
		if form.clearToken && next.Token != "" {
			s.setEditorError(tr("Enter a replacement token or clear the saved token."))
			return
		}
		next.HasToken = !form.clearToken && next.HasToken && next.Endpoint == search.Endpoint
		next.Enabled = search.Enabled
		*search = next
		form.requestID = "web-search-" + rand.Text()
		s.setEditorError("")
		a.saveSettingsWithID(form.requestID)
	})
}

func (s *capabilitySettingsState) finishSearchSave(err error) bool {
	form := &s.search
	form.requestID = ""
	if err != nil {
		s.setEditorError(err.Error())
		return true
	}
	form.draft = contracts.WebSearchSettings{}
	s.setEditorError("")
	form.open.Set(false)
	return false
}

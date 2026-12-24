package host

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	sessions "gcode/internal/session"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

//go:embed title_prompt.md
var titlePrompt string

const generatedTitleLimit = 20

type namingRun struct {
	cancel      context.CancelFunc
	providerIDs []string
}

// The initial title is always available immediately. A configured naming model
// may replace it once; an explicit rename invalidates the pending result.
func (e *Host) startNamingLocked(session contracts.Session, text string) {
	general, providers := e.state.Settings.General, e.providers
	if active := e.runs[session.ID]; active != nil {
		general, providers = active.General, active.Providers
	}
	key := general.ThreadNamingModel
	if key == "" || key == "first-message" || strings.TrimSpace(text) == "" {
		return
	}
	if key == "current-model" {
		key = session.ModelID
	}
	selection := contracts.ModelSelection{ModelID: key}
	providers = model.CloneProviders(providers)
	target, err := concreteTarget(providers, key, "")
	if err != nil {
		e.publishLocked(contracts.Event{Kind: contracts.EventSessionNamingFailed, SessionID: session.ID, Text: "The configured thread naming model is unavailable; the initial title was kept."})
		return
	}
	_, err = e.bindModelLocked(target.provider, target.model)
	if err != nil {
		e.publishLocked(contracts.Event{Kind: contracts.EventSessionNamingFailed, SessionID: session.ID, Text: "The configured thread naming model is invalid; the initial title was kept."})
		return
	}
	active := &sessions.Execution{Selection: selection, Model: target.model, Providers: providers}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	run := &namingRun{cancel: cancel, providerIDs: []string{target.provider.ID}}
	e.naming[session.ID] = run
	e.retainSessionDataLocked([]string{session.ID})
	prompt := []rune(contracts.DisplayPrompt(text))
	if len(prompt) > 4000 {
		prompt = prompt[:4000]
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		defer func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.releaseSessionDataLocked([]string{session.ID})
		}()
		bound := sessionModel{core: e, target: target, sessionID: session.ID, run: active}
		request := model.Request{
			History: []model.Message{{Role: "user", Text: string(prompt)}},
		}
		request.SetSystem("host/title_prompt.md", fmt.Sprintf(strings.TrimSpace(titlePrompt), generatedTitleLimit))
		result, callErr := bound.Stream(ctx, request, func(model.Delta) error { return nil })
		title := strings.Trim(strings.TrimSpace(result.Message.Text), "\"'“”`")
		if callErr == nil && (len(result.Message.Calls) != 0 || strings.ContainsAny(title, "\r\n") || title == "") {
			callErr = errors.New("invalid conversation title")
		}
		runes := []rune(title)
		if len(runes) > generatedTitleLimit {
			title = string(runes[:generatedTitleLimit])
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		if e.closed || e.naming[session.ID] != run {
			return
		}
		delete(e.naming, session.ID)
		index := e.state.SessionIndex(session.ID)
		if index < 0 || e.state.Sessions[index].Title != session.Title {
			return
		}
		if callErr != nil {
			e.publishLocked(contracts.Event{Kind: contracts.EventSessionNamingFailed, SessionID: session.ID, Text: "Thread naming failed; the initial title was kept."})
			return
		}
		e.state.Sessions[index].Title = title
		if err := e.persistLocked(session.ID); err != nil {
			e.state.Sessions[index].Title = session.Title
			e.publishLocked(contracts.Event{Kind: contracts.EventSessionNamingFailed, SessionID: session.ID, Text: "The generated thread title could not be saved."})
			return
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: session.ID})
	}()
}

func (e *Host) cancelNamingLocked(sessionID string) {
	if run := e.naming[sessionID]; run != nil {
		run.cancel()
		delete(e.naming, sessionID)
	}
}

func (e *Host) cancelProviderNamingLocked(providerID string) {
	for sessionID, run := range e.naming {
		if slices.Contains(run.providerIDs, providerID) {
			e.cancelNamingLocked(sessionID)
		}
	}
}

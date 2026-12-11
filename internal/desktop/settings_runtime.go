package desktop

import (
	"context"
	"crypto/rand"
	"slices"
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type runtimeSettingsState struct {
	connection                                contracts.ConnectionInfo
	remoteURL                                 string
	connectionSaving                          bool
	directory, directorySource                string
	provider                                  model.Provider
	key                                       string
	subagentOpen                              bool
	subagent                                  contracts.SubagentProfile
	subagentExisting                          bool
	subagentModel, subagentReasoning          string
	subagentToolsCustom                       bool
	subagentFieldErrors                       map[string]string
	subagentError                             string
	subagentPendingID, subagentPendingProfile string
	subagentCloseAfterSave                    bool
}

type runtimeModelDraft struct {
	lookupCancel    context.CancelFunc
	key             string
	model           model.Model
	context, output string
	lookup          uint64
	loading         bool
}

var configurableReasoningLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func draftRuntimeModel(m model.Model) runtimeModelDraft {
	m.InputTypes = append([]string(nil), m.InputTypes...)
	if !slices.Contains(m.InputTypes, "text") {
		m.InputTypes = append([]string{"text"}, m.InputTypes...)
	}
	m.ReasoningLevels = append([]string(nil), m.ReasoningLevels...)
	return runtimeModelDraft{key: rand.Text(), model: m, context: strconv.Itoa(m.ContextWindow), output: strconv.Itoa(m.MaxOutput)}
}

func (a *App) dataDirectorySettings() {
	c := ui.Current()
	info := a.state.Runtime
	if info == nil {
		return
	}
	state := &a.runtimeUI
	source := info.DataDirectory + "\n" + info.PendingDirectory
	activeDirectory := info.DataDirectory
	if info.PendingDirectory != "" {
		activeDirectory = info.PendingDirectory
	}
	if state.directorySource != source {
		state.directorySource, state.directory = source, activeDirectory
	}
	a.settingsCard(func() {
		current := ""
		if info.PendingDirectory != "" {
			current = info.DataDirectory
		}
		a.settingsRow("Data directory", current, func() {})
		ui.Column().Style(s.Padding(0, 16, 12, 16), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			input := designsystem.TextInput(c.Key("data-directory"), &state.directory).Label(tr("Data directory")).FillWidth()
			a.settingsInputCommit(input, func() {
				if state.directory != activeDirectory {
					a.dispatch(contracts.Command{Kind: "storage.change", Path: state.directory})
				}
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Browse…")).Disabled(info.Remote).OnClick(func() {
					window := a.win
					if window == nil {
						return
					}
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Directory: true, CreateDirectories: true})
						window.Update(func() {
							if a.closed {
								return
							}
							if err != nil {
								a.errorText = err.Error()
							} else if len(paths) > 0 {
								a.runtimeUI.directory = paths[0]
								a.dispatch(contracts.Command{Kind: "storage.change", Path: paths[0]})
							}
						})
					}()
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.PendingDirectory != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("The new directory takes effect after restart. Existing conversations stay in their original directories; no data is copied.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.StorageError != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Data directory change failed; the current directory is still active.")).Style(s.TextColor(a.palette.Readable(a.palette.Danger)))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(info.StorageError).Selectable().Style(s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.Remote {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("This directory belongs to the remote host. Restart the host to apply changes.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			}
		})
	})
}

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
	subagentVisible                           *ui.Signal[bool]
	subagentRevision                          *ui.Signal[uint64]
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
	lookupCancel            context.CancelFunc
	key                     string
	model                   model.Model
	context, output         string
	inputPrice, outputPrice string
	lookup                  uint64
	loading                 bool
}

var configurableReasoningLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func draftRuntimeModel(m model.Model) runtimeModelDraft {
	m.InputTypes = append([]string(nil), m.InputTypes...)
	if !slices.Contains(m.InputTypes, "text") {
		m.InputTypes = append([]string{"text"}, m.InputTypes...)
	}
	m.ReasoningLevels = append([]string(nil), m.ReasoningLevels...)
	return runtimeModelDraft{key: rand.Text(), model: m, context: strconv.Itoa(m.ContextWindow), output: strconv.Itoa(m.MaxOutput), inputPrice: strconv.FormatFloat(m.InputPrice, 'f', -1, 64), outputPrice: strconv.FormatFloat(m.OutputPrice, 'f', -1, 64)}
}

func (a *App) dataDirectorySettings() {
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
			input := designsystem.TextInput(&state.directory).Element.Key("data-directory").Label(tr("Data directory")).Style(s.Width(s.Fill))
			a.settingsInputCommit(input, func() {
				if state.directory != activeDirectory {
					a.dispatch(contracts.ChangeStorage{Path: state.directory})
				}
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				textButton(tr("Browse…")).Key("data-directory-browse").Disabled(info.Remote).OnClick(func() {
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
								a.setError(err.Error())
							} else if len(paths) > 0 {
								a.runtimeUI.directory = paths[0]
								a.dispatch(contracts.ChangeStorage{Path: paths[0]})
							}
						})
					}()
				})
			})
			if info.PendingDirectory != "" {
				ui.Text(tr("The new directory takes effect after restart. Existing conversations stay in their original directories; no data is copied.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			}
			if info.StorageError != "" {
				ui.Text(tr("Data directory change failed; the current directory is still active.")).Style(s.TextColor(a.palette.Readable(a.palette.Danger)))
				ui.Text(info.StorageError).Selectable().Style(s.TextColor(a.palette.Muted))
			}
			if info.Remote {
				ui.Text(tr("This directory belongs to the remote host. Restart the host to apply changes.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			}
		})
	})
}

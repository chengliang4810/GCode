package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Each visible conversation owns its editor. Promote the target before invoking
// operations that use the window selection, including send and file import.
func (a *App) splitComposer(leaf worklayout.Leaf, view paneFrame) {
	id := view.session
	session := a.sessionOfLeaf(leaf.ID)
	outerWidth := func() float32 { return composerOuterWidth(view.width(), a.composerTranscriptWidth(), false) }
	a.queueRows(id)
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(outerWidth), s.AlignSelf(s.Center), s.Padding(0, 16, 16, 16)).Children(func() {
		a.questionOrMessageComposer(id, "main:"+id, func() {
			controls := &composerController{App: a, sessionID: id, pane: leaf.ID, composerControls: &composerControls{modelID: session.ModelID, reasoning: session.ReasoningLevel}}
			controls.normalizeReasoning()
			draft := a.draftContent(id, nil).text
			readDraft := func() string {
				a.stagedComposerUpdates().Get()
				return a.draftContent(id, nil).text
			}
			running := func() bool {
				a.transcriptUpdates().Get()
				return sideSessionBusy(controls.currentSession())
			}
			action := func(hasText bool) (composerSendMode, bool) {
				a.stagedComposerUpdates().Get()
				a.transcriptUpdates().Get()
				content := a.draftContent(id, nil)
				ready := controls.selectedModel().ID != "" && !controls.modelNoAgents()
				hasContent := hasText || len(content.attachments)+len(content.annotations) > 0
				if !hasContent && contracts.RetryableRunID(a.state, id) != "" {
					return composerResume, ready
				}
				return composerMode(running(), hasContent, ready, a.activeTurnSendPreference().Get())
			}
			a.composerAttachedPanels(session, "main")
			a.nativeComposerSurface(composerSurfaceProps{
				keyPrefix: "pane:" + id + ":", draft: &draft, input: &composerInputState{}, controls: controls, surface: &view.cache.composerBounds,
				inputLabel: tr("Message to ") + session.Title, attachLabel: tr("Attach files to ") + session.Title,
				sendLabel: tr("Send message to ") + session.Title, stopLabel: tr("Stop response in ") + session.Title,
				fileDrop: a.composerFileDrop(leaf.ID),
				stopping: func() bool {
					a.transcriptUpdates().Get()
					return a.sessionRunStopping(id)
				},
				action: action, running: running, width: func() float32 { return max(0, outerWidth()-32) },
				onSend: func(text, delivery string) bool {
					a.activatePane(leaf.ID)
					return a.sessionID == id && a.send(text, delivery)
				},
				onStop:         func() { a.stopSideMessage(id) },
				onResume:       func() { a.resumeTurn(id) },
				onChooseAttach: func() { controls.forInteraction().chooseAttachments() },
				onFilesDrop:    func(paths []string) { controls.forInteraction().dropAttachments(paths) },
				renderStaged: func() {
					items := func() []contracts.Attachment {
						a.stagedComposerUpdates().Get()
						return a.draftContent(id, nil).attachments
					}
					ui.Show(func() bool { return len(items()) > 0 }, func() {
						ui.Row().Style(s.Wrap(true), s.Padding(12, 16, 0, 16), s.Gap(6)).Children(func() {
							ui.For(items, func(item contracts.Attachment) string { return item.ID }, func(item contracts.Attachment) {
								a.attachmentChipWithRemove(item, func() { controls.forInteraction().removeAttachment(item.ID) })
							})
						})
					})
				},
			})
			ui.Watch(readDraft, func(next, _ string) {
				if draft != next {
					draft = next
					a.syncPrompt(&controls.prompt, next)
				}
			})
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			ui.Row().Style(s.Width(s.Fill), s.Height(composerFooterHeight), s.Margin(0, 0, -8, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					type checkout struct {
						branch, cwd, path string
						git, missing      bool
					}
					ui.DynamicOn(func() checkout {
						a.transcriptUpdates().Get()
						a.paneSessionUpdates().Get()
						current := a.sessionOfLeaf(leaf.ID)
						project, _ := a.footerProjectByID(current.ProjectID)
						return checkout{current.Branch, current.CWD, project.Path, project.GitDetected, current.WorktreeMissing}
					}, func(state checkout) {
						if state.git {
							a.sessionCheckoutFooter(a.sessionOfLeaf(leaf.ID), state.path)
						}
					})
				})
				a.conversationMetricsView(id)
				a.composerUsage(session, &composerUsageState{}, true)
			})
		})
	})
	ui.Box().Style(s.Height(composerBottomInset))
}

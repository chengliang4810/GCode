package main

import (
	"context"
	"os"
	"slices"
	"time"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/remote"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) pickConversationFiles() {
	id, owner, address := a.openSession, a.link, a.deviceAddress
	if id == "" && !a.drafting || a.win == nil {
		return
	}
	owner.mu.Lock()
	client := owner.client
	owner.mu.Unlock()
	if client == nil {
		a.notice = a.t("Not connected to a host.")
		a.repaint()
		return
	}
	view := a.composerPosition()
	if view.pickingAttachments || view.sendingAttachments {
		return
	}
	view.pickingAttachments = true
	view.composerChanged()
	a.notice = ""
	a.repaint()
	window, title := a.win, a.t("Attach files")
	remainingCount, remainingBytes := contracts.MaxAttachmentCount-len(view.attachments), int64(contracts.MaxAttachmentBatchBytes)
	for _, attachment := range view.attachments {
		remainingBytes -= attachment.Size
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title, Multiple: true})
		var staged []contracts.Attachment
		if err == nil && len(paths) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			staged, err = uploadConversationFiles(ctx, client, id, paths, remainingCount, remainingBytes)
			cancel()
		}
		a.update(func() {
			defer view.composerChanged()
			view.pickingAttachments = false
			if !a.hasAttachmentDraft(address, id, view) {
				if len(staged) > 0 {
					go releaseConversationFiles(client, staged)
				}
				return
			}
			view.attachments = append(view.attachments, staged...)
			if err != nil && a.openSession == id && a.deviceAddress == address {
				a.notice = a.describe(wrap(err, "Could not attach the selected files."))
			}
			a.repaint()
		})
	}()
}

func (a *app) hasAttachmentDraft(address, id string, view *conversationNavigation) bool {
	drafts := a.navigation[address]
	return drafts != nil && (id == "" && &drafts.newChat.position == view || id != "" && drafts.conversations[id] == view)
}

func uploadConversationFiles(ctx context.Context, importer contracts.AttachmentImporter, id string, paths []string, remainingCount int, remainingBytes int64) ([]contracts.Attachment, error) {
	if len(paths) > remainingCount {
		return nil, fail("A conversation can have up to 20 attachments per message.")
	}
	files, err := attachmentio.Plan(contracts.AttachmentImportRequest{Paths: paths})
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		info, err := os.Stat(file.Path)
		if err != nil {
			return nil, err
		}
		remainingBytes -= info.Size()
		if remainingBytes < 0 {
			return nil, fail("Attachments exceed 96 MiB for this message.")
		}
	}
	var staged []contracts.Attachment
	for _, file := range files {
		items, err := importer.ImportAttachments(ctx, contracts.AttachmentImportRequest{SessionID: id, Paths: []string{file.Path}})
		staged = append(staged, items...)
		if err != nil {
			return staged, err
		}
	}
	return staged, nil
}

func (a *app) conversationAttachments(k tokens) {
	view := a.composerPosition()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(view.attachments) > 0 {
		// TODO(mygo 1.0): .MaxHeight(2 * k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("composer-attachments").Style(s.Width(s.Fill), s.MaxHeight(2*k.TapTarget)).Children(func() {
			for _, item := range view.attachments {
				// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Key("composer-attachment:"+item.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
					if attachmentIsImage(item.MIME) {
						// A picture is shown as its small preview, which opens
						// the full picture; the glyph holds its room until the
						// host's resource arrives.
						if preview := a.attachmentPicture(item.AssetRef); preview.picture != nil {
							open := ui.Row().Role(ui.RoleButton).Label(a.t("Open ") + item.Name).OnClick(func() { a.openTranscriptAttachment(item) })
							open.Children(func() { attachmentThumbnail(k, preview.picture) })
						} else {
							ui.Icon(icon("image")).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Muted)).AccessHidden(true)
						}
					} else {
						// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(icon("document")).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Muted)).AccessHidden(true)
					}
					// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(item.Name).Style(s.FontSize(k.Caption), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
					// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
					barIcon(k, "trash-bin-minimalistic", a.t("Remove attachment %s", item.Name),
						!a.link.connected() || view.pickingAttachments, func() {
							a.removeConversationFile(view, item)
						})
				})
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if view.pickingAttachments {
		// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.t("Uploading files…")).Key("attachment-uploading").Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
	}
}

func (a *app) removeConversationFile(view *conversationNavigation, item contracts.Attachment) {
	index := slices.IndexFunc(view.attachments, func(value contracts.Attachment) bool { return value.ID == item.ID })
	if index < 0 {
		return
	}
	owner := a.link
	owner.mu.Lock()
	client := owner.client
	owner.mu.Unlock()
	if client == nil {
		return
	}
	view.attachments = slices.Delete(view.attachments, index, index+1)
	view.composerChanged()
	a.repaint()
	go releaseConversationFiles(client, []contracts.Attachment{item})
}

func releaseConversationFiles(client *remote.Client, items []contracts.Attachment) {
	for _, item := range items {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = client.Execute(ctx, contracts.Command{Kind: "attachment.release", ID: item.ID})
		cancel()
	}
}

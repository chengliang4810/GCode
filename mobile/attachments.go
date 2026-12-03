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

func (a *app) conversationAttachments(c *ui.Context, k tokens) {
	view := a.composerPosition()
	if len(view.attachments) > 0 {
		ui.Scroll(c.Key("composer-attachments")).FillWidth().MaxHeight(2 * k.TapTarget).Children(func() {
			for _, item := range view.attachments {
				ui.Row(c.Key("composer-attachment:" + item.ID)).FillWidth().AlignItems(ui.Center).Gap(k.GapSmall).Children(func() {
					ui.Icon(c, icon("document")).Size(k.NavIcon, k.NavIcon).TextColor(k.Muted).AccessHidden(true)
					ui.Text(c, item.Name).FontSize(k.Caption).TextColor(k.Text).Grow(1).MinWidth(0).MaxLines(1)
					barIcon(c.Key("remove-attachment"), k, "trash-bin-minimalistic", a.t("Remove attachment %s", item.Name),
						!a.link.connected() || view.pickingAttachments, func() {
							a.removeConversationFile(view, item)
						})
				})
			}
		})
	}
	if view.pickingAttachments {
		ui.Text(c.Key("attachment-uploading"), a.t("Uploading files…")).FontSize(k.Caption).TextColor(k.Muted)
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

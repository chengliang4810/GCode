package workbench

import (
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui/editor"
)

// The editor can move to a different pane or session before either the command
// result or the file projection arrives. Both belong to this buffer snapshot.
type documentSave struct {
	buffer   editor.Snapshot
	text     string
	dispatch func(contracts.Operation, func(error) bool)
	next     *documentSave
}

func (d *document) saveCommand(text string) contracts.ChangeFile {
	return contracts.ChangeFile{Action: contracts.FileSave, ID: d.file.ID, DocumentID: d.file.DocumentID, Text: text, Version: d.file.Version}
}

func (s *State) save(id string) {
	if d := s.documents[id]; d != nil && !d.file.ReadOnly && !d.checkingFile && d.modified() {
		if d.conflict != nil {
			d.saveError = s.t("This file changed since it was opened.")
			d.refreshStatus()
			return
		}
		s.saveDocument(d)
	}
}

func (s *State) saveDocument(d *document) {
	buffer := d.editor.Buffer.Snapshot()
	d.editor.Buffer.EndGroup()
	// The window dispatcher outlives an individual pane. A project switch
	// can detach this buffer while the first save is still being confirmed.
	save := &documentSave{buffer: buffer, text: snapshotText(buffer), dispatch: s.Dispatch}
	if save.dispatch == nil {
		save.dispatch = s.commandWithResult
	}
	if pending := d.saving; pending != nil {
		pending.next = save
		if save.text == pending.text {
			pending.next = nil
		}
		return
	}
	d.submitSave(save)
}

func (d *document) submitSave(save *documentSave) {
	command := d.saveCommand(save.text)
	d.saving = save
	d.refreshStatus()
	save.dispatch(command, func(err error) bool {
		if d.saving != save {
			return true
		}
		if err != nil {
			d.saving = nil
			d.closeAfterSave, d.afterClose = false, nil
			d.saveError = err.Error()
			d.refreshStatus()
			return true
		}
		// The desktop may skip a job's projection after a session switch.
		// Success still confirms exactly the bytes accepted by the host.
		if next := d.acceptSave(contracts.FileVersion([]byte(save.text))); next != nil {
			next()
		}
		return true
	})
}

func (d *document) acceptSave(version uint64) func() {
	save := d.saving
	d.file.Version, d.file.Content = version, save.text
	d.editor.Buffer.MarkSavedAt(save.buffer)
	d.saving, d.conflict, d.saveError = nil, nil, ""
	d.refreshStatus()
	if d.modified() && (save.next == nil || save.next.text != d.fileText()) {
		d.closeAfterSave, d.afterClose = false, nil
	}
	if save.next == nil {
		return nil
	}
	return func() {
		if d.saving == nil && !d.file.ReadOnly && !d.checkingFile && d.conflict == nil {
			d.submitSave(save.next)
		}
	}
}

func (d *document) reconcileText(f contracts.File) func() {
	previous := d.file
	d.file = f
	d.editor.ReadOnly, d.editor.Label = f.ReadOnly, f.Name
	if !f.Loaded {
		d.file.Content, d.file.Version = previous.Content, previous.Version
		d.file.DocumentID, d.file.DocumentBranch = previous.DocumentID, previous.DocumentBranch
		return nil
	}
	if previous.DocumentID != "" && previous.DocumentBranch != f.DocumentBranch && d.modified() {
		d.file = previous
		d.conflict, d.saving = &f, nil
		d.closeAfterSave, d.afterClose = false, nil
		return nil
	}
	// A successful command can precede its snapshot. Re-applying the last
	// projection while switching scopes must not roll back the accepted save.
	observed := d.observedVersion
	d.observedVersion = f.Version
	if save := d.saving; save != nil && f.Content == save.text {
		return d.acceptSave(f.Version)
	}
	if f.Version == previous.Version || f.Version == observed && d.conflict == nil {
		d.file.Content, d.file.Version = previous.Content, previous.Version
		return nil
	}
	if f.Content == previous.Content {
		d.conflict = nil
		return nil
	}
	dirty := d.modified()
	d.saving, d.saveError = nil, ""
	d.closeAfterSave, d.afterClose = false, nil
	if dirty {
		d.file.Content, d.file.Version = previous.Content, previous.Version
		d.conflict = &f
	} else {
		d.editor.Buffer.Reset(f.Content)
		d.conflict = nil
	}
	return nil
}

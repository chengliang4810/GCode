package workbench

import (
	"errors"
	"fmt"
	"strings"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// QuoteDrag captures the source at drag start. Only a successful drop may
// request a Git patch, and the receiver owns the destination draft.
type QuoteDrag struct {
	Text string
	load func(func(string))
}

func (q QuoteDrag) Deliver(insert func(string)) {
	if q.load != nil {
		q.load(insert)
		return
	}
	if q.Text != "" {
		insert(q.Text)
	}
}

func quoteBlock(source, content string) string {
	source = strings.Join(strings.Fields(source), " ")
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if len(content) > 128<<10 {
		content = strings.ToValidUTF8(content[:128<<10], "") + "\n…"
	}
	// A quoted document must not grant access via nested resource links.
	text := "> " + source
	if content != "" {
		text += "\n> " + strings.ReplaceAll(strings.TrimSuffix(content, "\n"), "\n", "\n> ")
	}
	return strings.ReplaceAll(text, "](gcode", "]\\(gcode")
}

func (s *State) quoteHandle(key, label string, value func() any) {
	designsystem.InlineIconButton(tr(label)).Key(key).KeepFocus().
		DragFrom(value).DragLook(designsystem.DragLift()).OnDragging(s.fileDragHeld).Children(func() {
		size := design.Controls().IconSize
		ui.Icon(assets.Icon("drag-handle")).Style(style.Width(size), style.Height(size))
	})
}

func (d *document) dragContent() any {
	if !d.previewMode().Peek() && d.editor != nil {
		var parts []string
		b := d.editor.Buffer
		for _, sel := range d.editor.Selections() {
			start, end := sel.Start(), sel.End()
			if start == end {
				continue
			}
			source := fmt.Sprintf("%s L%d–%d", d.file.Path, b.Pos(start).Line+1, b.Pos(end-1).Line+1)
			parts = append(parts, quoteBlock(source, b.Slice(start, end)))
		}
		if len(parts) > 0 {
			return QuoteDrag{Text: strings.Join(parts, "\n\n")}
		}
	}
	return filePayload(d.file)
}

func diffQuote(path string, d *editor.DiffState) QuoteDrag {
	var out strings.Builder
	lines, selected := d.SelectedLines()
	write := func(buf *editor.Buffer, start, end int, mark string) {
		for i := start; i < end && out.Len() < 128<<10; i++ {
			out.WriteString(mark)
			out.WriteString(buf.Line(i))
			out.WriteByte('\n')
		}
	}
	if selected {
		buffer, side := d.New, "new"
		if lines.Side == editor.DiffOld {
			buffer, side = d.Old, "old"
		}
		path = fmt.Sprintf("%s (%s L%d–%d)", path, side, lines.Start+1, lines.End+1)
		write(buffer, lines.Start, min(lines.End+1, buffer.LineCount()), "")
	} else {
		for _, h := range d.Hunks() {
			if out.Len() >= 128<<10 {
				out.WriteString("…")
				break
			}
			oldStart, newStart := h.OldStart, h.NewStart
			if h.OldEnd > h.OldStart {
				oldStart++
			}
			if h.NewEnd > h.NewStart {
				newStart++
			}
			fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, h.OldEnd-h.OldStart, newStart, h.NewEnd-h.NewStart)
			write(d.Old, h.OldStart, h.OldEnd, "-")
			write(d.New, h.NewStart, h.NewEnd, "+")
		}
	}
	return QuoteDrag{Text: quoteBlock("Diff — "+path, out.String())}
}

func (s *State) commitQuote(commit contracts.Commit) QuoteDrag {
	request := contracts.GitPatchRequest{Scope: contracts.GitHistoryRequest{SessionID: s.scopeID, ProjectID: s.ProjectID}, SHA: commit.SHA}
	header := "Git — " + commit.SHA + " — " + commit.Subject + " — " + commit.Author
	return QuoteDrag{load: func(insert func(string)) {
		service, ok := s.backend.(contracts.GitPatchService)
		if !ok {
			s.reportLinkError(errors.New(s.t("Git history is unavailable")))
			return
		}
		ctx := s.ctx
		s.gitTask(ctx, func() func() {
			patch, err := service.GitPatch(ctx, request)
			return func() {
				if err != nil {
					s.reportLinkError(err)
					return
				}
				insert(quoteBlock(header, patch))
			}
		})
	}}
}

func ElementQuote(a contracts.Annotation) QuoteDrag {
	var lines []string
	for _, value := range []string{a.URL, a.Element, a.Selector, a.Role, a.Name, a.Text} {
		if value != "" {
			lines = append(lines, value)
		}
	}
	return QuoteDrag{Text: quoteBlock(a.Title, strings.Join(lines, "\n"))}
}

func filePayload(f contracts.File) FileDrag {
	return FileDrag{ID: f.ID, ProjectID: f.ProjectID, Path: f.Path, Directory: f.Kind == "directory"}
}

func (drag TabDrag) File() (FileDrag, bool) {
	if drag.Kind == "file" && drag.source != nil {
		if d := drag.source.documents[drag.ID]; d != nil && d.file.Path != "" {
			return filePayload(d.file), true
		}
	}
	return FileDrag{}, false
}

func selectedFiles(files []contracts.File) any {
	if len(files) == 0 {
		return nil
	}
	drag := filePayload(files[0])
	for _, other := range files[1:] {
		if other.ProjectID == drag.ProjectID && other.Path != "" {
			drag.Others = append(drag.Others, other.Path)
		}
	}
	return drag
}

// BoardQuote keeps a board task readable even when the target chat belongs
// to a different project.
func BoardQuote(board contracts.Board, card contracts.BoardCard) QuoteDrag {
	body := card.Body
	if card.SessionID != "" {
		body += "\nSession " + card.SessionID
	}
	return QuoteDrag{Text: quoteBlock(board.Name+" — "+card.Title+" — "+card.ID, body)}
}

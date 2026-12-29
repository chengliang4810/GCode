package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"gcode/internal/agent"
	"gcode/internal/browser/pinchtab"
	"gcode/internal/contracts"
	"gcode/internal/htmlrender"
	"gcode/internal/model"
)

type htmlInput struct {
	HTML      string `json:"html"`
	Path      string `json:"path"`
	PreviewID string `json:"preview_id"`
	Title     string `json:"title"`
	Height    int    `json:"height"`
	Width     int    `json:"width"`
	Dark      bool   `json:"dark"`
}

func htmlDefinition(preview bool) model.Tool {
	fields := map[string]any{
		"html": map[string]any{"type": "string", "description": "Self-contained HTML up to 512 KiB. Inline scripts, CSS and data URIs only."},
		"path": map[string]any{"type": "string", "description": "A complete .html document in the working directory, instead of html."},
	}
	schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
	if preview {
		fields["width"] = map[string]any{"type": "integer", "minimum": 240, "maximum": 1600, "description": "CSS pixels. Default 728, use 375 for phones."}
		fields["dark"] = map[string]any{"type": "boolean", "description": "Preview in dark mode."}
		return model.Tool{Name: "html_preview", Description: "Check html or path in an isolated browser before publishing. Returns layout measurements and a preview_id.", Parameters: schema}
	}
	fields["title"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 120}
	fields["height"] = map[string]any{"type": "integer", "minimum": htmlrender.MinHeight, "maximum": htmlrender.MaxHeight, "description": "Initial height in CSS pixels. Omit to use the measured height."}
	fields["preview_id"] = map[string]any{"type": "string", "description": "Reuse the latest checked page in this turn instead of sending html or path again."}
	schema["required"] = []string{"title"}
	return model.Tool{Name: "html_render", Description: "Show an interactive HTML visual inline in this conversation. Supply exactly one of preview_id, html or path.", Parameters: schema}
}

// sessionTool calls are serial. Retain only the most recent preview for this
// turn so publishing it cannot race a file edit or repeat a large tool input.
func (t *turn) htmlTools(images bool) []agent.Tool {
	var lastID, lastPage string
	var lastHeight int
	render := sessionTool{definition: htmlDefinition(false), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var input htmlInput
		if err := json.Unmarshal(raw, &input); err != nil {
			return model.ToolOutput{}, err
		}
		if htmlrender.Title(input.Title) == "" {
			return model.ToolOutput{}, errors.New("provide a title of 1 to 120 characters")
		}
		var page string
		height := input.Height
		if input.PreviewID != "" {
			if input.PreviewID != lastID || input.HTML != "" || input.Path != "" {
				return model.ToolOutput{}, errors.New("provide only the latest preview_id for this turn, or resend the HTML")
			}
			page = lastPage
			if height == 0 {
				height = lastHeight
			}
		} else {
			var err error
			page, err = htmlrender.Source(t.session.CWD, input.HTML, input.Path)
			if err != nil {
				return model.ToolOutput{}, err
			}
			if height == 0 {
				height = htmlrender.DefaultHeight
			}
		}
		items, err := t.live.core.ImportAttachments(ctx, contracts.AttachmentImportRequest{
			SessionID: t.session.ID, Clipboard: &contracts.ClipboardAttachment{Name: "visual.html", Data: []byte(page)},
		})
		if err != nil {
			return model.ToolOutput{}, err
		}
		file := items[0]
		t.pendingHTML = file.ID
		file.Height = htmlrender.ClampHeight(height)
		file.MIME = "text/html"
		return model.ToolOutput{Text: "Published inline. Only add conclusions the visual does not already show.", Data: file}, nil
	}}
	chrome, err := pinchtab.FindChrome(os.Getenv("GCODE_CHROME"))
	if err != nil {
		return []agent.Tool{render}
	}
	preview := sessionTool{definition: htmlDefinition(true), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var input htmlInput
		if err := json.Unmarshal(raw, &input); err != nil {
			return model.ToolOutput{}, err
		}
		source, err := htmlrender.Source(t.session.CWD, input.HTML, input.Path)
		if err != nil {
			return model.ToolOutput{}, err
		}
		if input.Width == 0 {
			input.Width = htmlrender.DefaultWidth
		}
		size, capture, err := htmlrender.Preview(ctx, chrome, source, input.Dark, input.Width)
		if err != nil {
			return model.ToolOutput{}, err
		}
		var output model.ToolOutput
		if images {
			_, image, err := screenshotImage(capture, size.Height)
			if err != nil {
				return model.ToolOutput{}, err
			}
			output.Images = []model.Image{image}
		}
		lastID, lastPage, lastHeight = contracts.NewID("preview"), source, size.Height
		output.Text = fmt.Sprintf("preview_id=%s width=%d contentHeight=%d horizontalOverflow=%d errors=%d.", lastID, size.Width, size.Height, size.Overflow, size.Errors)
		if size.Errors > 0 || size.Overflow > 0 || size.Height > htmlrender.MaxHeight {
			output.Text += " Fix errors, overflow or excessive height before publishing."
		} else {
			output.Text += " Call html_render with title and preview_id to publish."
		}
		return output, nil
	}}
	return []agent.Tool{preview, render}
}

// A post-tool hook can reject the result after the upload has finished.
// The agent drains started tools even on cancellation, so release the draft
// here if the message never took ownership of it.
func (t *turn) finishHTML(event agent.ToolEnded, publishErr error) error {
	id := t.pendingHTML
	t.pendingHTML = ""
	file, ok := event.Data.(contracts.Attachment)
	if id == "" || (publishErr == nil && event.Err == nil && ok && file.ID == id) {
		return publishErr
	}
	return errors.Join(publishErr, t.live.core.releaseAttachment(context.Background(), id))
}

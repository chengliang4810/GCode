package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gcode/internal/model"
)

func resultHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func imageHash(image model.Image) string {
	return resultHash(fmt.Sprintf("%s:%d:%d:%s", image.MIME, image.Width, image.Height, image.DataSHA256()))
}

// Decisions are made only for the new result. Searching the current context,
// rather than an ever-growing read cache, makes dedup safe after compact/resume.
func prepareToolResult(ctx context.Context, store func(context.Context, string) (string, error), history []model.Message, call model.Call, message model.Message) (model.Message, error) {
	if !message.IsError && call.Name == "read" && (message.OutputFile == "" || message.ContentHash != "") && len(message.Images) == 0 {
		key := message.ContentHash
		if message.OutputFile == "" {
			key = resultHash(message.Text)
		}
		for _, prior := range history {
			if prior.Role == "tool" && !prior.IsError && prior.ContentHash == key {
				message.ContentHash = ""
				message.Text = "Identical read content is still available in tool result " + prior.CallID + "."
				if prior.OutputFile != "" {
					message.Text += "\nFull output: " + prior.OutputFile
				}
				return message, nil
			}
		}
		message.ContentHash = key
	}
	message = deduplicateImages(history, message)
	if message.OutputFile != "" && (call.Name == "read" || call.Name == "shell") {
		return labelToolOutput(message)
	}
	return PrepareOutput(ctx, store, message)
}

func toolTextTooLarge(text string) bool {
	return len(text) > maxToolBytes || strings.Count(strings.TrimSuffix(text, "\n"), "\n") >= maxToolLines
}

// PrepareOutput preserves large text before replacing it with a bounded preview.
// A known OutputFile reuses an already preserved result without writing it again.
func PrepareOutput(
	ctx context.Context,
	store func(context.Context, string) (string, error),
	message model.Message,
) (model.Message, error) {
	large := toolTextTooLarge(message.Text)
	if !large && message.OutputFile == "" {
		return message, nil
	}
	if message.OutputFile == "" && store != nil {
		path, err := store(ctx, message.Text)
		if err != nil {
			return message, fmt.Errorf("preserve full output: %w", err)
		}
		if strings.TrimSpace(path) == "" {
			return message, errors.New("output storage returned an empty path")
		}
		message.OutputFile = path
	}
	if large {
		message.Text = toolOutputPreview(message.Text)
	}
	if message.OutputFile == "" {
		return message, nil
	}
	return labelToolOutput(message)
}

func labelToolOutput(message model.Message) (model.Message, error) {
	if strings.TrimSpace(message.OutputFile) == "" {
		return message, errors.New("output storage returned an empty path")
	}
	prefix := "Complete output saved to: " + message.OutputFile + "\n"
	if !strings.HasPrefix(message.Text, prefix) {
		message.Text = prefix + "This is an incomplete preview. Read with offset/limit via the read tool.\n\n" + message.Text
	}
	return message, nil
}

func toolOutputPreview(text string) string {
	const marker = "\n…\n"
	const halfBytes = (maxToolBytes - len(marker)) / 2
	const halfLines = (maxToolLines - 1) / 2
	head, tail := 0, len(text)
	for range halfLines {
		end := lineEnd(text, head)
		if end > halfBytes {
			break
		}
		head = end
		if head == len(text) {
			break
		}
	}
	for range halfLines {
		start := strings.LastIndexByte(text[:tail-1], '\n') + 1
		if len(text)-start > halfBytes {
			break
		}
		tail = start
		if tail == 0 {
			break
		}
	}
	if head == 0 {
		head = min(halfBytes, len(text))
		for head > 0 && head < len(text) && !utf8.RuneStart(text[head]) {
			head--
		}
	}
	if tail == len(text) {
		tail = max(0, len(text)-halfBytes)
		for tail < len(text) && !utf8.RuneStart(text[tail]) {
			tail++
		}
	}
	return strings.TrimSuffix(text[:head], "\n") + marker + text[tail:]
}

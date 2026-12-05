package main

import (
	"context"
	"crypto/rand"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

const fileTerminalOutputLimit = 64 << 10

var terminalEscape = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[ -/]*[@-Z\\-_])`)

type fileTerminal struct {
	host                   string
	request                contracts.ProjectPathRequest
	id                     string
	visible                bool
	cancel                 context.CancelFunc
	stream                 contracts.TerminalStream
	input, output, problem string
	writing                bool
}

func (a *app) openFileTerminal() {
	a.link.mu.Lock()
	client, host := a.link.client, a.link.host
	a.link.mu.Unlock()
	if client == nil {
		return
	}
	request := contracts.ProjectPathRequest{ProjectID: a.fileProjectID, Path: a.fileDir}
	previous := a.fileTerminal
	if previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	t := &fileTerminal{host: host, request: request, visible: true}
	if previous != nil && previous.host == host && previous.request == request {
		t.id = previous.id
	}
	create := t.id == ""
	if create {
		t.id = "terminal_" + rand.Text()
	}
	id := t.id
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	a.fileTerminal = t
	a.repaint()
	go func() {
		defer cancel()
		if create {
			createCtx, stop := context.WithTimeout(ctx, 30*time.Second)
			err := client.Execute(createCtx, contracts.Command{Kind: "terminal.create", ID: id, ProjectID: request.ProjectID, Path: request.Path})
			stop()
			if err != nil {
				a.update(func() {
					if a.fileTerminal == t && t.visible {
						t.id = ""
						t.problem = a.describe(err)
					}
				})
				return
			}
		}
		stream, err := client.OpenTerminal(ctx, id)
		if err != nil {
			a.update(func() {
				if a.fileTerminal == t && t.visible {
					t.problem = a.describe(err)
				}
			})
			return
		}
		defer stream.Close()
		a.update(func() {
			if a.fileTerminal == t && t.visible {
				t.stream = stream
			}
		})
		buffer := make([]byte, 4096)
		for {
			n, readErr := stream.Read(buffer)
			if n > 0 {
				output := string(buffer[:n])
				a.update(func() {
					if a.fileTerminal == t && t.visible {
						t.output += output
						if len(t.output) > fileTerminalOutputLimit {
							t.output = t.output[len(t.output)-fileTerminalOutputLimit:]
						}
					}
				})
			}
			if readErr != nil {
				break
			}
		}
		a.update(func() {
			if a.fileTerminal == t && t.visible {
				t.stream = nil
				t.problem = a.t("Terminal disconnected.")
			}
		})
	}()
}

func (a *app) hideFileTerminal() {
	if t := a.fileTerminal; t != nil && t.visible {
		t.visible = false
		t.stream = nil
		t.cancel()
		a.repaint()
	}
}

func (a *app) writeFileTerminal(t *fileTerminal, input string) {
	stream := t.stream
	if stream == nil || t.writing {
		return
	}
	t.writing = true
	go func() {
		_, err := io.WriteString(stream, input)
		a.update(func() {
			if a.fileTerminal != t || !t.visible {
				return
			}
			t.writing = false
			if err != nil {
				t.problem = a.describe(err)
			}
		})
	}()
}

func (a *app) closeFileTerminal(t *fileTerminal) {
	a.link.mu.Lock()
	client, host := a.link.client, a.link.host
	a.link.mu.Unlock()
	if client == nil || host != t.host || t.writing || t.id == "" {
		return
	}
	id := t.id
	t.writing = true
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := client.Execute(ctx, contracts.Command{Kind: "terminal.close", ID: id})
		a.update(func() {
			if a.fileTerminal != t {
				return
			}
			t.writing = false
			if err != nil {
				t.problem = a.describe(err)
				return
			}
			a.hideFileTerminal()
			a.fileTerminal = nil
		})
	}()
}

func (a *app) fileTerminalView(c *ui.Context, k tokens, t *fileTerminal) {
	phoneBar(c, k, barOptions{Title: a.t("Terminal"), Leading: func() {
		barIcon(c.Key("terminal-back"), k, "alt-arrow-left", a.t("Back"), false, a.hideFileTerminal)
	}, Trailing: func() {
		barIcon(c.Key("terminal-reconnect"), k, "refresh", a.t("Reconnect"), t.stream != nil, a.openFileTerminal)
	}})
	filePathHeading(c, k, a.directoryLabel())
	ui.Scroll(c.Key("terminal-output")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		output := terminalEscape.ReplaceAllString(t.output, "")
		ui.Text(c, strings.ToValidUTF8(strings.ReplaceAll(output, "\r", ""), "�")).FillWidth().Padding(k.PagePadding)
	})
	if t.problem != "" {
		cardNote(c, k, t.problem, k.Muted)
	}
	cardField(c.Key("terminal-input"), k, a.t("Terminal input"), "", &t.input, "")
	ui.Row(c).Children(func() {
		barEntry(c.Key("terminal-send"), k, barEntryOptions{Label: a.t("Send"), Disabled: t.stream == nil || t.writing, OnClick: func() {
			if t.stream != nil && !t.writing {
				a.writeFileTerminal(t, t.input+"\r")
				t.input = ""
			}
		}})
		barEntry(c.Key("terminal-interrupt"), k, barEntryOptions{Label: "Ctrl+C", Disabled: t.stream == nil || t.writing, OnClick: func() { a.writeFileTerminal(t, "\x03") }})
		barEntry(c.Key("terminal-close"), k, barEntryOptions{Label: a.t("Close terminal"), Disabled: t.id == "" || t.writing, OnClick: func() { a.closeFileTerminal(t) }})
	})
}

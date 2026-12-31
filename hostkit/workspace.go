package hostkit

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/htmlrender"
	"gcode/internal/i18n"
	"gcode/internal/i18n/service"
	"gcode/internal/remote"
)

// ResourceRequest belongs to one presentation, even for identical references.
type ResourceRequest struct {
	client *remote.Client
	ref    string
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *Client) PrepareResource(ref string) *ResourceRequest {
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	return &ResourceRequest{client: c.client, ref: ref, ctx: ctx, cancel: cancel}
}

func (r *ResourceRequest) Cancel() { r.cancel() }

func (r *ResourceRequest) Load() ([]byte, error) {
	defer r.cancel()
	return r.client.ReadResource(r.ctx, r.ref)
}

// VisualPage is used only for published visuals. Project HTML previews stay static.
func (c *Client) VisualPage(ref string, dark bool) ([]byte, error) {
	data, err := c.PrepareResource(ref).Load()
	if err != nil {
		return nil, err
	}
	page, err := htmlrender.Document(string(data), dark)
	return []byte(page), err
}

func VisualHeight(title string) int {
	size, ok := htmlrender.ParseSize(title)
	if !ok {
		return 0
	}
	return htmlrender.ClampHeight(size.Height)
}

func (c *Client) Files(projectID, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	result, err := c.client.ListProjectFiles(ctx, contracts.ProjectPathRequest{ProjectID: projectID, Path: path})
	if err != nil {
		return nil, err
	}
	index := make(map[string]string)
	for _, f := range c.client.LocalSnapshot().Files {
		if f.ProjectID == projectID && !f.ReadOnly {
			index[f.Path] = f.ID
		}
	}
	for j := range result.Files {
		f := &result.Files[j]
		f.ID = index[f.Path]
		f.ReadOnly = f.ID == ""
	}
	return json.Marshal(result)
}

func (c *Client) Download(projectID, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	result, err := c.client.DownloadProjectFile(ctx, contracts.ProjectPathRequest{ProjectID: projectID, Path: path}, "")
	return result.Data, err
}

func (c *Client) Preview(projectID, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	result, err := c.client.PreviewProjectFile(ctx, contracts.ProjectPathRequest{ProjectID: projectID, Path: path})
	if err != nil {
		return nil, err
	}
	if result.Unavailable {
		return nil, errors.New("文件不支持文本预览")
	}
	return []byte(result.Content), nil
}

func (c *Client) Rename(id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("会话名称不能为空")
	}
	return c.client.UpdateSession(c.ctx, contracts.UpdateSession{ID: id, Title: &title})
}
func (c *Client) Pin(id string, enabled bool) error {
	return c.client.UpdateSession(c.ctx, contracts.UpdateSession{ID: id, Pinned: &enabled})
}
func (c *Client) Archive(id string, enabled bool) error {
	return c.client.ArchiveSession(c.ctx, contracts.ArchiveSession{ID: id, Enabled: enabled})
}

func (c *Client) DeleteSession(id string) error {
	return c.client.DeleteSession(c.ctx, contracts.DeleteSession{ID: id})
}

func (c *Client) History(id, after string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	page, err := c.client.Messages(ctx, id, 50, after)
	if err != nil {
		return nil, err
	}
	if !page.HasMore {
		page.NextAfter = ""
	}
	v := view{Messages: []item{}}
	general := c.client.LocalSnapshot().Settings.General
	v.appendMessages(page.Messages, general.CompactMode, general.AutoExpandToolGroups)
	return json.Marshal(struct {
		Messages []item
		Next     string
		Total    int
	}{v.Messages, page.NextAfter, page.Total})
}
func (c *Client) CreateTerminal(projectID, sessionID string) error {
	return c.client.CreateTerminal(c.ctx, contracts.CreateTerminal{ProjectID: projectID, SessionID: sessionID})
}
func (c *Client) EndTerminal(id string) error {
	return c.client.CloseTerminal(c.ctx, contracts.CloseTerminal{ID: id})
}

type Terminal struct{ stream contracts.TerminalStream }

func (c *Client) Attach(id string) (*Terminal, error) {
	stream, err := c.client.OpenTerminal(c.ctx, id)
	if err != nil {
		return nil, err
	}
	return &Terminal{stream}, nil
}
func (t *Terminal) Receive() ([]byte, error) {
	data := make([]byte, 32768)
	n, err := t.stream.Read(data)
	if n > 0 {
		return data[:n], nil
	}
	if errors.Is(err, io.EOF) {
		return []byte{}, nil
	}
	return nil, err
}
func (t *Terminal) SendBytes(data []byte) error {
	n, err := t.stream.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
func (t *Terminal) Fit(cols, rows int) error { return t.stream.Resize(cols, rows) }
func (t *Terminal) Detach()                  { _ = t.stream.Close() }

func (c *Client) EditQueued(session, id, expectedText, text string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	err := c.client.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: session, ID: id, ExpectedText: &expectedText, Text: text})
	if err == nil {
		return nil
	}
	if errors.Is(err, contracts.ErrQueueChanged) {
		return errors.New("这条排队消息已在别处修改。草稿已保留，请核对最新内容。")
	}
	if message := service.ErrorMessage(i18n.Chinese, err); message != "" {
		return errors.New(message)
	}
	return errors.New("保存结果未确认。草稿已保留，请检查连接并核对队列中的消息。")
}

func (c *Client) RemoveQueued(session, id string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return c.client.RemoveQueuedMessage(ctx, contracts.RemoveQueuedMessage{SessionID: session, ID: id})
}

func (c *Client) SteerQueued(session, id, runID string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return c.client.SteerQueuedMessage(ctx, contracts.SteerQueuedMessage{SessionID: session, ID: id, RunID: runID})
}

func (c *Client) RunQueued(session, id string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return c.client.RunQueuedMessage(ctx, contracts.RunQueuedMessage{SessionID: session, ID: id})
}

func (c *Client) ResumeQueue(session, pauseID string) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return c.client.ResumeQueue(ctx, contracts.ResumeQueue{SessionID: session, PauseID: pauseID})
}

func (c *Client) MoveQueued(session, id string, target string, after bool) error {
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	return c.client.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{SessionID: session, Reorder: &contracts.ReorderInput{SourceID: id, TargetID: target, After: after}})
}

func (c *Client) changeFile(input contracts.ChangeFile) error {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	return c.client.ChangeFile(ctx, input)
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\") && !strings.EqualFold(name, ".git")
}

func (c *Client) CreateFile(projectID, directory, name string, folder bool) error {
	if !validName(name) || (directory != "" && (path.Clean(directory) != directory || strings.HasPrefix(directory, "/") || strings.Contains(directory, "\\") || directory == ".." || strings.HasPrefix(directory, "../"))) {
		return errors.New("文件路径无效")
	}
	return c.changeFile(contracts.ChangeFile{Action: contracts.FileCreate, ProjectID: projectID, Path: path.Join(directory, name), Enabled: folder})
}
func (c *Client) RenameFile(fileID, name string) error {
	if !validName(name) {
		return errors.New("文件名无效")
	}
	return c.changeFile(contracts.ChangeFile{Action: contracts.FileRename, ID: fileID, Name: name})
}
func (c *Client) DeleteFile(fileID string) error {
	return c.changeFile(contracts.ChangeFile{Action: contracts.FileDelete, ID: fileID})
}

// OpenEditor binds the editable draft to the host document. A project
// preview can also be read by viewers and does not open an editor.
func (c *Client) OpenEditor(fileID, original string) (string, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	if err := c.client.ChangeFile(ctx, contracts.ChangeFile{Action: contracts.FileOpen, ID: fileID}); err != nil {
		return "", err
	}
	reply, err := c.client.State(ctx, string(contracts.DomainFiles))
	if err != nil {
		return "", err
	}
	var files []struct {
		ID, DocumentID   string
		Loaded, ReadOnly bool
		Version          uint64
	}
	if err := json.Unmarshal(reply.Value, &files); err != nil {
		return "", err
	}
	for _, f := range files {
		if f.ID == fileID && f.Loaded && !f.ReadOnly && f.DocumentID != "" {
			if f.Version != 0 && f.Version != contracts.FileVersion([]byte(original)) {
				break
			}
			return f.DocumentID, nil
		}
	}
	return "", errors.New("文件已变更或不可编辑，请重新打开")
}

func (c *Client) SaveFile(fileID, documentID, original, text string) error {
	if documentID == "" {
		return errors.New("请先打开文件编辑器")
	}
	return c.changeFile(contracts.ChangeFile{Action: contracts.FileSave, ID: fileID, DocumentID: documentID, Version: contracts.FileVersion([]byte(original)), Text: text})
}

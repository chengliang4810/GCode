package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

const Instructions = `<collaboration_mode>
Plan mode. Explore the workspace without modifying files or system state. Do not implement changes, even when asked. Use request_user_input to resolve important decisions you cannot determine by inspection. Keep planning separate from update_plan.
Once decisions are complete, return one full Markdown proposal between these tags on their own lines:
<proposed_plan>
# Title
Summary, implementation steps, verification and assumptions.
</proposed_plan>
The host saves the proposal and waits for explicit approval. Return a complete replacement when revising it.
</collaboration_mode>`

func Parse(reply string) (markdown, display string, err error) {
	const open, close = "<proposed_plan>", "</proposed_plan>"
	startTag, start, end, after := -1, -1, -1, -1
	offset := 0
	fence := ""
	for line := range strings.SplitAfterSeq(reply, "\n") {
		value := strings.TrimSpace(line)
		pos := offset
		offset += len(line)
		if fence != "" {
			if strings.HasPrefix(value, fence) && strings.Trim(value, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(value, "```") || strings.HasPrefix(value, "~~~") {
			fence = value[:len(value)-len(strings.TrimLeft(value, value[:1]))]
			continue
		}
		switch value {
		case open:
			if start != -1 || end != -1 {
				return "", reply, errors.New("expected one plan proposal")
			}
			startTag, start = pos, offset
		case close:
			if start == -1 || end != -1 {
				return "", reply, errors.New("unexpected end of plan proposal")
			}
			end, after = pos, offset
		}
	}
	if start == -1 {
		return "", reply, nil
	}
	if end < start {
		return "", reply, errors.New("incomplete plan proposal")
	}
	markdown = strings.TrimSpace(reply[start:end]) + "\n"
	if err := validate(markdown); err != nil {
		return "", reply, err
	}
	return markdown, reply[:startTag] + reply[start:end] + reply[after:], nil
}

func validate(markdown string) error {
	if strings.TrimSpace(markdown) == "" || strings.IndexByte(markdown, 0) >= 0 || len(markdown) > contracts.MaxPlanBytes || !utf8.ValidString(markdown) {
		return errors.New("provide a non-empty UTF-8 Markdown plan up to 256 KiB")
	}
	return nil
}

func version(markdown string) string {
	digest := sha256.Sum256([]byte(markdown))
	return hex.EncodeToString(digest[:])
}

func name(projectID, id string) (string, error) {
	if projectID == "" {
		projectID = "personal"
	}
	name := projectID + "-" + id + ".md"
	if len(id) != sha256.Size*2 || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") {
		return "", errors.New("invalid plan identity")
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", errors.New("invalid plan identity")
	}
	return name, nil
}

func Save(folder *os.Root, session contracts.Session, markdown string) (contracts.PlanDocument, error) {
	if err := validate(markdown); err != nil {
		return contracts.PlanDocument{}, err
	}
	doc := contracts.PlanDocument{SessionID: session.ID, ID: version(markdown), Markdown: markdown}
	filename, err := name(session.ProjectID, doc.ID)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	if err = storage.WriteBytesRoot(folder, filename, []byte(markdown)); err != nil {
		return contracts.PlanDocument{}, err
	}
	doc.Path = filepath.Join(folder.Name(), filename)
	return doc, nil
}

func Read(folder *os.Root, session contracts.Session) (contracts.PlanDocument, error) {
	filename, err := name(session.ProjectID, session.PlanID)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	info, err := folder.Lstat(filename)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > contracts.MaxPlanBytes {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	file, err := folder.Open(filename)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	if !os.SameFile(info, opened) {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, contracts.MaxPlanBytes+1))
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	markdown := string(data)
	if validate(markdown) != nil || version(markdown) != session.PlanID {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	return contracts.PlanDocument{SessionID: session.ID, ID: session.PlanID, Markdown: markdown, Path: filepath.Join(folder.Name(), filename)}, nil
}

func RemoveSaved(folder *os.Root) error {
	entries, err := fs.ReadDir(folder.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		stem, markdown := strings.CutSuffix(entry.Name(), ".md")
		sep := strings.LastIndexByte(stem, '-')
		if !markdown || sep <= 0 || !entry.Type().IsRegular() {
			continue
		}
		session := contracts.Session{ProjectID: stem[:sep], PlanID: stem[sep+1:]}
		if _, err := Read(folder, session); err != nil {
			continue
		}
		if err := folder.Remove(entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

func Export(directory, relative, markdown string) (string, error) {
	if err := validate(markdown); err != nil {
		return "", err
	}
	relative = strings.TrimSpace(relative)
	if directory == "" || !filepath.IsAbs(directory) || !filepath.IsLocal(relative) || strings.Contains(relative, ":") || !strings.EqualFold(filepath.Ext(relative), ".md") || strings.EqualFold(filepath.Base(relative), ".md") {
		return "", errors.New("enter a relative Markdown path inside the project")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, err := root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("a file already exists at %q", relative)
	}
	if err != nil {
		return "", err
	}
	if _, err = file.WriteString(markdown); err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		_ = root.Remove(relative)
		return "", err
	}
	return filepath.Join(directory, relative), nil
}

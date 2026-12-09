package main

import (
	"context"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"

	"github.com/egoist/mygo/ui"
)

func (a *app) transcriptImageLoader() func(string) (ui.ImageSource, error) {
	owner := a.link
	if owner == nil {
		return nil
	}
	session, ok := owner.session(a.openSession)
	if !ok || session.ProjectID == "" {
		return nil
	}
	for _, project := range owner.fileProjects() {
		if project.ID == session.ProjectID && project.Path != "" {
			return func(dest string) (ui.ImageSource, error) {
				request, ok := transcriptImageRequest(dest, project.ID, project.Path)
				if !ok {
					return nil, fail("The host could not preview the file.")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				version, err := owner.cachedProjectFile(ctx, "", request)
				if err != nil {
					return nil, err
				}
				picture := decodeHostFilePicture(version.Body)
				if picture == nil {
					return nil, fail("The host could not preview the file.")
				}
				return picture, nil
			}
		}
	}
	return nil
}

func transcriptImageRequest(dest, projectID, root string) (contracts.ProjectPathRequest, bool) {
	target, err := linktarget.Parse(dest)
	if err != nil || target.Kind != linktarget.File || target.Line != 0 {
		return contracts.ProjectPathRequest{}, false
	}
	_, relative, inside, err := linktarget.ResolveFile(target.Path, root)
	if err != nil || !inside || relative == "" || relative == "." {
		return contracts.ProjectPathRequest{}, false
	}
	return contracts.ProjectPathRequest{ProjectID: projectID, Path: relative}, true
}

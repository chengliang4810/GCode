package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type teamToolContextKey struct{}

func (e *Engine) teamMemberTools(session contracts.Session, tools []agent.Tool, resuming []model.Call, profiles []contracts.SubagentProfile) ([]agent.Tool, error) {
	if session.TeamID == "" {
		return tools, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	team := e.executingTeamLocked(session.ID)
	if team == nil {
		return nil, context.Canceled
	}
	i := slices.IndexFunc(team.Members, func(member contracts.TeamMember) bool { return member.ID == session.TeamMemberID })
	if i < 0 {
		return nil, errors.New("team member role is unavailable")
	}
	member := &team.Members[i]
	if index := slices.IndexFunc(profiles, func(profile contracts.SubagentProfile) bool { return profile.ID == member.Profile.ID }); index >= 0 {
		current := profiles[index]
		if current.Disabled {
			return nil, fmt.Errorf("team member profile %q was disabled", current.ID)
		}
		tools = slices.DeleteFunc(tools, func(tool agent.Tool) bool {
			name := tool.Definition().Name
			if name == "TeamTask" || name == "SendMessage" || name == "AskUserQuestion" {
				return false
			}
			return deniedSubagentTool(current.DisallowedTools, name) ||
				len(current.Tools) > 0 && !matchesSubagentTool(current.Tools, name)
		})
	}
	if member.Tools == nil {
		for _, tool := range tools {
			member.Tools = append(member.Tools, tool.Definition().Name)
		}
		if err := e.persistLocked(team.SessionID, session.ID); err != nil {
			member.Tools = nil
			return nil, err
		}
	}
	tools = slices.DeleteFunc(tools, func(tool agent.Tool) bool {
		return !slices.Contains(member.Tools, tool.Definition().Name)
	})
	for _, call := range resuming {
		if !slices.ContainsFunc(tools, func(tool agent.Tool) bool { return tool.Definition().Name == call.Name }) {
			return nil, fmt.Errorf("the pending tool %q is no longer available to this member", call.Name)
		}
	}
	return tools, nil
}

func (e *Engine) runTeamHook(ctx context.Context, session contracts.Session, input agent.HookInput, run func(context.Context, agent.HookInput) (agent.HookResult, error)) (agent.HookResult, error) {
	e.mu.Lock()
	team := e.executingTeamLocked(session.ID)
	e.mu.Unlock()
	if team == nil || ctx.Value(teamToolContextKey{}) != nil {
		return run(ctx, input)
	}
	ctx = agent.WithInlineHooks(context.WithValue(ctx, teamToolContextKey{}, true))
	release, err := e.teamWorkspaceGate(ctx, session.CWD)
	if err != nil {
		return agent.HookResult{}, err
	}
	defer release()
	call := model.Call{ID: id("team-hook"), Name: string(input.Event)}
	e.mu.Lock()
	team = e.executingTeamLocked(session.ID)
	if team == nil || team.Status != "active" || e.closed || ctx.Err() != nil {
		e.mu.Unlock()
		return agent.HookResult{}, context.Canceled
	}
	checkpoint := e.teamCheckpoints[session.ID]
	prior := checkpoint
	checkpoint.TeamID, checkpoint.Continue = team.ID, true
	checkpoint.Effects = maps.Clone(prior.Effects)
	if checkpoint.Effects == nil {
		checkpoint.Effects = make(map[string]teamEffect)
	}
	checkpoint.Effects[call.ID] = teamEffect{Call: call, Hook: true}
	e.setTeamCheckpointLocked(session.ID, checkpoint)
	if err := e.persistLocked(session.ID, team.SessionID); err != nil {
		e.setTeamCheckpointLocked(session.ID, prior)
		e.mu.Unlock()
		return agent.HookResult{}, err
	}
	e.mu.Unlock()
	result, runErr := run(ctx, input)
	if runErr != nil || ctx.Err() != nil {
		return result, errors.Join(runErr, ctx.Err())
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	prior = e.teamCheckpoints[session.ID]
	checkpoint = prior
	checkpoint.Effects = maps.Clone(prior.Effects)
	delete(checkpoint.Effects, call.ID)
	e.setTeamCheckpointLocked(session.ID, checkpoint)
	if err := e.persistLocked(session.ID); err != nil {
		e.setTeamCheckpointLocked(session.ID, prior)
		return result, err
	}
	return result, nil
}

func teamInternalTool(name string) bool {
	switch name {
	case "TeamCreate", "Agent", "TeamTask", "SendMessage", "TeamFinish", "AskUserQuestion", "TodoWrite", "goal_read":
		return true
	default:
		return false
	}
}

func teamReadOnlyTool(name string) bool {
	switch name {
	case "Read", "ListDirectory", "Glob", "Grep", "ContextStatus", "SearchContext":
		return true
	default:
		return false
	}
}

func (e *Engine) teamWorkspaceGate(ctx context.Context, cwd string) (func(), error) {
	cwd = filepath.Clean(cwd)
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	if runtime.GOOS == "windows" {
		cwd = strings.ToLower(cwd)
	}
	value, _ := e.teamWorkspaceGates.LoadOrStore(cwd, make(chan struct{}, 1))
	gate := value.(chan struct{})
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func contentDigest(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

func teamFileDigest(cwd, path string) (string, error) {
	relative, err := filepath.Rel(cwd, path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", errors.New("file is outside the team workspace")
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return "", errors.New("team file version requires a regular file no larger than 32 MiB")
	}
	file, err := root.Open(relative)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, io.LimitReader(file, (32<<20)+1))
	if err != nil {
		return "", err
	}
	if size > 32<<20 {
		return "", errors.New("file grew while checking its version")
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

type teamToolFile struct {
	FilePath   string  `json:"file_path"`
	Path       string  `json:"path"`
	Content    *string `json:"content"`
	Background bool    `json:"run_in_background"`
}

func teamFilePath(cwd string, input teamToolFile) string {
	path := input.FilePath
	if path == "" {
		path = input.Path
	}
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return path
}

func (e *Engine) beforeTeamTool(ctx context.Context, session contracts.Session, run *activeRun, call model.Call, hasHooks bool) (context.Context, func(), error) {
	noop := func() {}
	e.mu.Lock()
	team := e.executingTeamLocked(session.ID)
	if team == nil {
		checkpoint := e.teamCheckpoints[session.ID]
		if session.TeamID != "" || (run.teamAuthorized && checkpoint.TeamID != "" &&
			call.Name != "TeamFinish" && call.Name != "TeamCreate" && e.runs[session.ID] == run) {
			e.mu.Unlock()
			return ctx, nil, fmt.Errorf("%w: team has ended", agent.ErrToolCheckpoint)
		}
		if call.Name == "TeamCreate" {
			run.teamCallID = call.ID
			if err := e.persistLocked(session.ID); err != nil {
				e.mu.Unlock()
				return ctx, nil, fmt.Errorf("%w: %w", agent.ErrToolCheckpoint, err)
			}
		}
		e.mu.Unlock()
		return ctx, noop, nil
	}
	if team.Status != "active" {
		e.mu.Unlock()
		return ctx, nil, fmt.Errorf("%w: team is paused", agent.ErrToolCheckpoint)
	}
	teamID, leadID := team.ID, team.SessionID
	if !teamReadOnlyTool(call.Name) {
		run.teamCallID = call.ID
	}
	e.mu.Unlock()

	var input teamToolFile
	_ = json.Unmarshal([]byte(call.Arguments), &input)
	path := teamFilePath(session.CWD, input)
	if call.Name == "Read" && path != "" {
		before, err := teamFileDigest(session.CWD, path)
		return ctx, func() {
			if err != nil {
				return
			}
			after, err := teamFileDigest(session.CWD, path)
			if err != nil || before != after {
				return
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			checkpoint := e.teamCheckpoints[session.ID]
			if checkpoint.ReadFiles == nil {
				checkpoint.ReadFiles = make(map[string]string)
			}
			checkpoint.ReadFiles[path] = after
			e.setTeamCheckpointLocked(session.ID, checkpoint)
		}, nil
	}
	if teamReadOnlyTool(call.Name) || teamInternalTool(call.Name) {
		return ctx, noop, nil
	}
	if call.Name == "Bash" && input.Background {
		return ctx, nil, errors.New("team Bash runs in the foreground so the host can checkpoint the result")
	}
	release, err := e.teamWorkspaceGate(ctx, session.CWD)
	if err != nil {
		return ctx, nil, fmt.Errorf("%w: %w", agent.ErrToolCheckpoint, err)
	}
	fail := func(err error) (context.Context, func(), error) {
		release()
		return ctx, nil, err
	}
	var digest string
	if call.Name == "Edit" || call.Name == "Write" {
		digest, err = teamFileDigest(session.CWD, path)
		if err != nil {
			return fail(err)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	team = e.executingTeamLocked(session.ID)
	if team == nil || team.ID != teamID || team.Status != "active" || e.closed || ctx.Err() != nil {
		return fail(fmt.Errorf("%w: team is no longer running", agent.ErrToolCheckpoint))
	}
	checkpoint := e.teamCheckpoints[session.ID]
	if digest != "" {
		previous, read := checkpoint.ReadFiles[path]
		if digest != "missing" && (!read || previous != digest) || read && previous != digest {
			return fail(errors.New("the file changed or has not been read by this teammate; read the current file before writing"))
		}
	}
	old := checkpoint
	checkpoint.Effects = maps.Clone(checkpoint.Effects)
	if checkpoint.Effects == nil {
		checkpoint.Effects = make(map[string]teamEffect)
	}
	effect := teamEffect{Call: call}
	if call.Name == "Write" && input.Content != nil && !hasHooks {
		effect.Path, effect.After = path, contentDigest(*input.Content)
	}
	checkpoint.Effects[call.ID] = effect
	checkpoint.TeamID, checkpoint.Continue = teamID, true
	e.setTeamCheckpointLocked(session.ID, checkpoint)
	if err := e.persistLocked(session.ID, leadID); err != nil {
		e.setTeamCheckpointLocked(session.ID, old)
		return fail(fmt.Errorf("%w: %w", agent.ErrToolCheckpoint, err))
	}
	return agent.WithInlineHooks(context.WithValue(ctx, teamToolContextKey{}, true)), release, nil
}

func (e *Engine) verifyTeamEffectsLocked(sessionID string) error {
	checkpoint := e.teamCheckpoints[sessionID]
	if len(checkpoint.Effects) == 0 {
		return nil
	}
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return errors.New("team session not found")
	}
	cwd := e.state.Sessions[index].CWD
	for callID, effect := range checkpoint.Effects {
		if effect.Path == "" || effect.After == "" {
			continue
		}
		actual, err := teamFileDigest(cwd, effect.Path)
		if err == nil && actual == effect.After {
			if err := e.resolveTeamEffectLocked(sessionID, callID, "completed", "Verified the saved file contents at "+effect.Path+"."); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) validateTeamTool(ctx context.Context, session contracts.Session, call model.Call, raw json.RawMessage) error {
	rewrittenInput := string(raw) != call.Arguments
	if !rewrittenInput && call.Name != "Edit" && call.Name != "Write" {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.executingTeamLocked(session.ID) == nil {
		return nil
	}
	var rewritten, original teamToolFile
	if json.Unmarshal(raw, &rewritten) != nil || json.Unmarshal([]byte(call.Arguments), &original) != nil {
		return errors.New("invalid rewritten team tool input")
	}
	if call.Name == "Bash" && rewritten.Background {
		return errors.New("team Bash runs in the foreground")
	}
	path := teamFilePath(session.CWD, rewritten)
	switch call.Name {
	case "Read":
		if path != teamFilePath(session.CWD, original) {
			return errors.New("team Read cannot establish a file version across a hook path rewrite")
		}
	case "Edit", "Write":
		digest, err := teamFileDigest(session.CWD, path)
		if err != nil {
			return err
		}
		checkpoint := e.teamCheckpoints[session.ID]
		previous, read := checkpoint.ReadFiles[path]
		if digest != "missing" && (!read || previous != digest) || read && previous != digest {
			return errors.New("the rewritten file changed or has not been read; read the current file before writing")
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", agent.ErrToolCheckpoint, err)
	}
	checkpoint := e.teamCheckpoints[session.ID]
	if effect, ok := checkpoint.Effects[call.ID]; ok && rewrittenInput {
		previous := checkpoint
		effect.Call.Arguments = string(raw)
		effect.Path, effect.After = "", ""
		checkpoint.Effects = maps.Clone(checkpoint.Effects)
		checkpoint.Effects[call.ID] = effect
		e.setTeamCheckpointLocked(session.ID, checkpoint)
		if err := e.persistLocked(session.ID); err != nil {
			e.setTeamCheckpointLocked(session.ID, previous)
			return fmt.Errorf("%w: %w", agent.ErrToolCheckpoint, err)
		}
	}
	return nil
}

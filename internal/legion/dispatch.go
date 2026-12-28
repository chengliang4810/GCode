package legion

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

type Dispatch struct {
	JobID        string
	OperationID  string
	ProjectID    string
	MemberID     string
	Agent        string
	ModelID      string
	Reasoning    string
	Title        string
	Prompt       string
	Stage        contracts.LegionStage
	ReadOnly     bool
	Paths        []string
	Worktree     bool
	WorktreePath string
	Branch       string
}

// Claim durably reserves a single job. The caller starts it outside host locks.
func (s *Service) Claim() (Dispatch, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Operations {
		op := &s.state.Operations[i]
		if !op.Active() || op.Stage == contracts.LegionFailed || op.Stage == contracts.LegionStopping {
			continue
		}
		for j := range op.Jobs {
			job := &op.Jobs[j]
			if job.Status != contracts.LegionJobPending || job.Stage != op.Stage {
				continue
			}
			member := memberByID(op.Members, job.MemberID)
			d := Dispatch{
				JobID: job.ID, OperationID: op.ID, ProjectID: op.ProjectID,
				MemberID: member.ID, Agent: member.Agent, ModelID: member.ModelID, Reasoning: member.Reasoning,
				Stage: job.Stage, Paths: slices.Clone(job.Paths), ReadOnly: job.Stage != contracts.LegionImplementing,
				Title:        fmt.Sprintf("%s / %s / %s", op.SquadName, member.Name, stageName(job.Stage)),
				Prompt:       prompt(op, job, member),
				Worktree:     op.Template == contracts.LegionAssault && job.Stage == contracts.LegionImplementing,
				WorktreePath: job.WorktreePath, Branch: job.Branch,
			}
			next := s.state.Clone()
			next.Operations[i].Jobs[j].Status = contracts.LegionJobStarting
			next.Operations[i].UpdatedAt = time.Now().UTC()
			if err := s.save(next); err != nil {
				return Dispatch{}, false, err
			}
			return d, true, nil
		}
	}
	return Dispatch{}, false, nil
}

func findJob(state *contracts.LegionState, id string) (*contracts.LegionOperation, *contracts.LegionJob) {
	for i := len(state.Operations) - 1; i >= 0; i-- {
		op := &state.Operations[i]
		for j := range op.Jobs {
			if op.Jobs[j].ID == id {
				return op, &op.Jobs[j]
			}
		}
	}
	return nil, nil
}

func (s *Service) Started(jobID, sessionID string) error {
	return s.StartedIn(jobID, sessionID, "", "")
}

// StartedIn must succeed before the host runs a candidate in its own worktree.
func (s *Service) StartedIn(jobID, sessionID, worktreePath, branch string) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("legion session ID is required")
	}
	if worktreePath != "" {
		if !filepath.IsAbs(worktreePath) {
			return errors.New("legion worktree path must be absolute")
		}
		resolved, err := filepath.EvalSymlinks(worktreePath)
		if err != nil {
			return fmt.Errorf("resolve legion worktree: %w", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		identity, err := gitworkspace.Output(ctx, resolved, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--absolute-git-dir")
		if err != nil {
			return fmt.Errorf("inspect legion worktree: %w", err)
		}
		parts := strings.Split(identity, "\n")
		if len(parts) != 3 || !gitworkspace.SamePath(parts[0], resolved) ||
			!gitworkspace.SamePath(filepath.Dir(parts[2]), filepath.Join(parts[1], "worktrees")) {
			return errors.New("race requires a linked Git worktree")
		}
		ref, err := gitworkspace.Output(ctx, resolved, "symbolic-ref", "--quiet", "HEAD")
		if err != nil || ref != "refs/heads/"+branch {
			return errors.New("race worktree branch does not match the candidate")
		}
		worktreePath = resolved
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Clone()
	op, job := findJob(&next, jobID)
	if job == nil || job.Status != contracts.LegionJobStarting {
		return errors.New("legion job is no longer starting")
	}
	race := op.Template == contracts.LegionAssault && job.Stage == contracts.LegionImplementing
	if race {
		if worktreePath == "" || strings.TrimSpace(branch) == "" {
			return errors.New("race candidate requires its own worktree and branch")
		}
		if job.WorktreePath != "" && (!gitworkspace.SameRecordedPath(worktreePath, job.WorktreePath) || branch != job.Branch) {
			return errors.New("race retry must reuse its candidate worktree and branch")
		}
	} else if worktreePath != "" || branch != "" {
		return errors.New("unexpected legion worktree")
	}
	for _, operation := range next.Operations {
		for _, prior := range operation.Jobs {
			if prior.SessionID == sessionID {
				return errors.New("legion session already bound")
			}
			if !race || prior.WorktreePath == "" || operation.ID == op.ID && prior.MemberID == job.MemberID {
				continue
			}
			a, b := filepath.ToSlash(prior.WorktreePath), filepath.ToSlash(worktreePath)
			if containsPath(a, b) || containsPath(b, a) || operation.ProjectID == op.ProjectID && strings.EqualFold(prior.Branch, branch) {
				return errors.New("race candidates cannot share worktrees or branches")
			}
		}
	}
	now := time.Now().UTC()
	op.UpdatedAt = now
	job.Status, job.SessionID, job.StartedAt = contracts.LegionJobRunning, sessionID, now
	job.WorktreePath, job.Branch = worktreePath, branch
	return s.save(next)
}

// Finish records execution failures as job state. An error returned here means
// the result could not be recorded, so the caller may retry the same delivery.
func (s *Service) Finish(jobID, output string, runErr error) error {
	return s.finish(jobID, output, runErr, true)
}

// FailStart releases a binding rolled back by the host before execution.
func (s *Service) FailStart(jobID string, cause error) error {
	if cause == nil {
		return errors.New("legion launch failure reason is required")
	}
	return s.finish(jobID, "", cause, false)
}

func (s *Service) finish(jobID, output string, runErr error, started bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Clone()
	op, job := findJob(&next, jobID)
	if job == nil {
		return errors.New("legion job not found")
	}
	if !started && (job.Status == contracts.LegionJobRunning || job.Status == contracts.LegionJobStopping) {
		job.SessionID, job.StartedAt = "", time.Time{}
		// A new checkout is removed on rollback. A previous candidate's
		// accepted tree still belongs to that member and must be reused.
		if job.WorktreePath != "" && !slices.ContainsFunc(op.Jobs, func(prior contracts.LegionJob) bool {
			return prior.ID != job.ID && prior.MemberID == job.MemberID && prior.WorktreePath == job.WorktreePath
		}) {
			job.WorktreePath, job.Branch = "", ""
		}
	}
	now := time.Now().UTC()
	switch job.Status {
	case contracts.LegionJobStopped, contracts.LegionJobDone, contracts.LegionJobFailed:
		return nil
	case contracts.LegionJobStopping:
		job.Status, job.FinishedAt = contracts.LegionJobStopped, now
		op.UpdatedAt = now
		stop(squadByID(&next, op.SquadID), op, now)
		return s.save(next)
	case contracts.LegionJobStarting:
		if runErr == nil {
			return errors.New("legion job has no bound session")
		}
	case contracts.LegionJobRunning:
	default:
		return errors.New("legion job was not claimed")
	}
	op.UpdatedAt = now
	job.Status, job.Output, job.FinishedAt = contracts.LegionJobDone, strings.TrimSpace(output), now
	if runErr == nil && job.Output == "" {
		runErr = errors.New("legion session ended without a final response")
	}
	if runErr == nil {
		runErr = advance(op, job, now)
	}
	if runErr != nil {
		job.Status, job.Error = contracts.LegionJobFailed, runErr.Error()
		op.Stage, op.Error = contracts.LegionFailed, job.Error
	}
	return s.save(next)
}

func (s *Service) Stopping() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sessions []string
	for _, op := range s.state.Operations {
		if op.Stage != contracts.LegionStopping {
			continue
		}
		for _, job := range op.Jobs {
			if job.Status == contracts.LegionJobStopping {
				sessions = append(sessions, job.SessionID)
			}
		}
	}
	return sessions
}

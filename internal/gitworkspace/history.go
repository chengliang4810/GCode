package gitworkspace

import (
	"context"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func History(ctx context.Context, directory string) (contracts.GitHistoryResult, error) {
	result := contracts.GitHistoryResult{}
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return result, nil
		}
		return result, err
	}
	result.Root, result.Repository = root, true
	output, err := Output(ctx, directory, "log", "--no-color", "--no-show-signature", "--decorate=short", "--all", "--topo-order", "--max-count=501", "--format=%H%x00%P%x00%s%x00%an%x00%aI%x00%D%x00")
	if err != nil {
		return result, err
	}
	if output == "" {
		return result, nil
	}
	fields := strings.Split(output, "\x00")
	for len(fields) >= 6 {
		date, err := time.Parse(time.RFC3339, fields[4])
		if err != nil {
			return result, err
		}
		commit := contracts.Commit{SHA: strings.TrimSpace(fields[0]), Parents: strings.Fields(fields[1]), Subject: fields[2], Author: fields[3], AuthoredAt: date}
		for _, ref := range strings.Split(fields[5], ",") {
			if ref = strings.TrimSpace(ref); ref != "" {
				commit.Refs = append(commit.Refs, ref)
			}
		}
		result.Commits = append(result.Commits, commit)
		fields = fields[6:]
	}
	if len(result.Commits) > 500 {
		result.Truncated = true
		result.Commits = result.Commits[:500]
	}
	return result, nil
}

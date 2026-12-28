package gitworkspace

import (
	"context"
	"errors"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func History(ctx context.Context, directory string) (contracts.GitHistoryResult, error) {
	result := contracts.GitHistoryResult{}
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		if errors.Is(err, errNotRepository) {
			return result, nil
		}
		return result, err
	}
	result.Root, result.Repository = root, true
	// Git forbids control bytes in ref names. Keep decorations in the same
	// observation as the commits, with a separate delimiter from the fields.
	const format = "--format=%H%x00%P%x00%s%x00%an%x00%aI%x00%(decorate:prefix=,suffix=,separator=%x1f)%x00"
	output, err := Output(ctx, directory, "log", "--no-color", "--no-show-signature", "--decorate=short", "--all", "--topo-order", "--max-count=501", format)
	if err != nil {
		return result, err
	}
	if output == "" {
		return result, nil
	}
	fields := strings.Split(output, "\x00")
	for len(fields) >= 6 {
		if strings.HasPrefix(fields[5], "%(decorate:") {
			return result, errors.New("Git history requires Git 2.43 or later for ref decorations")
		}
		date, err := time.Parse(time.RFC3339, fields[4])
		if err != nil {
			return result, err
		}
		commit := contracts.Commit{SHA: strings.TrimSpace(fields[0]), Parents: strings.Fields(fields[1]), Subject: fields[2], Author: fields[3], AuthoredAt: date}
		if fields[5] != "" {
			commit.Refs = strings.Split(fields[5], "\x1f")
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

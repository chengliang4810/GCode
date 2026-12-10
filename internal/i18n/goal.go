package i18n

import (
	"time"

	"gcode/internal/contracts"
)

func GoalWaitLabel(wait *contracts.GoalWait) string {
	if wait != nil {
		switch wait.Kind {
		case contracts.GoalWaitRetry:
			return "Waiting to retry"
		case contracts.GoalWaitInput:
			return "Waiting for an answer"
		case contracts.GoalWaitStorage:
			return "Waiting for storage"
		case contracts.GoalWaitModel:
			return "Waiting for model access"
		case contracts.GoalWaitContext:
			return "Waiting for a model with more context"
		case contracts.GoalWaitTask:
			return "Waiting for background work"
		case contracts.GoalWaitProgress:
			return "Waiting for new information"
		case contracts.GoalWaitExternal:
			return "Waiting for a prerequisite"
		}
	}
	return "Waiting"
}

func GoalTiming(language string, goal *contracts.SessionGoal, now time.Time) (progress, retry string) {
	if goal.LastProgressAt != nil {
		progress = In(language, "Last progress %s", MessageTime(language, *goal.LastProgressAt, now))
	}
	if goal.Phase == contracts.GoalWaiting && goal.Wait != nil && goal.Wait.RetryAt != nil {
		retry = In(language, "Next retry %s", MessageTime(language, *goal.Wait.RetryAt, now))
	}
	return
}

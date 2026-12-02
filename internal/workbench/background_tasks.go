package workbench

func (s *State) OpenBackgroundTasks(sessionID string) {
	if sessionID != "" && s.RenderBackgroundTasks != nil {
		s.choose("background-tasks", sessionID, "Background tasks")
	}
}

func (s *State) OpenBackgroundTask(taskID, title string) {
	if taskID != "" && s.RenderBackgroundTask != nil {
		s.choose("background-task", taskID, title)
	}
}

package remote

import (
	"context"

	"gcode/internal/contracts"
)

func (c *Client) CreateSession(ctx context.Context, input contracts.CreateSession) error {
	return c.submit(ctx, input)
}

func (c *Client) ForkSession(ctx context.Context, input contracts.ForkSession) error {
	return c.submit(ctx, input)
}

func (c *Client) UpdateSession(ctx context.Context, input contracts.UpdateSession) error {
	return c.submit(ctx, input)
}

func (c *Client) AcknowledgeSession(ctx context.Context, input contracts.AcknowledgeSession) error {
	return c.submit(ctx, input)
}

func (c *Client) ArchiveSession(ctx context.Context, input contracts.ArchiveSession) error {
	return c.submit(ctx, input)
}

func (c *Client) DeleteSession(ctx context.Context, input contracts.DeleteSession) error {
	return c.submit(ctx, input)
}

func (c *Client) RetrySessionStorage(ctx context.Context, input contracts.RetrySessionStorage) error {
	return c.submit(ctx, input)
}

func (c *Client) ReorderSession(ctx context.Context, input contracts.ReorderSession) error {
	return c.submit(ctx, input)
}

func (c *Client) ReorderProjectSession(ctx context.Context, input contracts.ReorderProjectSession) error {
	return c.submit(ctx, input)
}

func (c *Client) CreateGroup(ctx context.Context, input contracts.CreateGroup) error {
	return c.submit(ctx, input)
}

func (c *Client) RenameGroup(ctx context.Context, input contracts.RenameGroup) error {
	return c.submit(ctx, input)
}

func (c *Client) DeleteGroup(ctx context.Context, input contracts.DeleteGroup) error {
	return c.submit(ctx, input)
}

func (c *Client) ReorderGroup(ctx context.Context, input contracts.ReorderGroup) error {
	return c.submit(ctx, input)
}

func (c *Client) SendMessage(ctx context.Context, input contracts.SendMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) StopMessage(ctx context.Context, input contracts.StopMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) RetryMessage(ctx context.Context, input contracts.RetryMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) AnswerQuestion(ctx context.Context, input contracts.AnswerQuestion) error {
	return c.submit(ctx, input)
}

func (c *Client) RemoveQueuedMessage(ctx context.Context, input contracts.RemoveQueuedMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) SteerQueuedMessage(ctx context.Context, input contracts.SteerQueuedMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) RunQueuedMessage(ctx context.Context, input contracts.RunQueuedMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) ResumeQueue(ctx context.Context, input contracts.ResumeQueue) error {
	return c.submit(ctx, input)
}

func (c *Client) EditQueuedMessage(ctx context.Context, input contracts.EditQueuedMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) MoveQueuedMessage(ctx context.Context, input contracts.MoveQueuedMessage) error {
	return c.submit(ctx, input)
}

func (c *Client) StopTask(ctx context.Context, input contracts.StopTask) error {
	return c.submit(ctx, input)
}

func (c *Client) ReleaseAttachment(ctx context.Context, input contracts.ReleaseAttachment) error {
	return c.submit(ctx, input)
}

func (c *Client) UpdateGoal(ctx context.Context, input contracts.UpdateGoal) error {
	return c.submit(ctx, input)
}

func (c *Client) CreateProject(ctx context.Context, input contracts.CreateProject) error {
	return c.submit(ctx, input)
}

func (c *Client) RenameProject(ctx context.Context, input contracts.RenameProject) error {
	return c.submit(ctx, input)
}

func (c *Client) DeleteProject(ctx context.Context, input contracts.DeleteProject) error {
	return c.submit(ctx, input)
}

func (c *Client) RefreshProjectFiles(ctx context.Context, input contracts.RefreshProjectFiles) error {
	return c.submit(ctx, input)
}

func (c *Client) ChangeFile(ctx context.Context, input contracts.ChangeFile) error {
	return c.submit(ctx, input)
}

func (c *Client) CreateTerminal(ctx context.Context, input contracts.CreateTerminal) error {
	return c.submit(ctx, input)
}

func (c *Client) CloseTerminal(ctx context.Context, input contracts.CloseTerminal) error {
	return c.submit(ctx, input)
}

func (c *Client) UpdateTerminal(ctx context.Context, input contracts.UpdateTerminal) error {
	return c.submit(ctx, input)
}

func (c *Client) ChangeGitRef(ctx context.Context, input contracts.ChangeGitRef) error {
	return c.submit(ctx, input)
}

func (c *Client) UpdateSettings(ctx context.Context, input contracts.UpdateSettings) error {
	return c.submit(ctx, input)
}

func (c *Client) SaveProvider(ctx context.Context, input contracts.SaveProvider) error {
	return c.submit(ctx, input)
}

func (c *Client) DeleteProvider(ctx context.Context, input contracts.DeleteProvider) error {
	return c.submit(ctx, input)
}

func (c *Client) TestProvider(ctx context.Context, input contracts.TestProvider) error {
	return c.submit(ctx, input)
}

func (c *Client) FetchProviderModels(ctx context.Context, input contracts.FetchProviderModels) error {
	return c.submit(ctx, input)
}

func (c *Client) ReorderProvider(ctx context.Context, input contracts.ReorderProvider) error {
	return c.submit(ctx, input)
}

func (c *Client) ChangeStorage(ctx context.Context, input contracts.ChangeStorage) error {
	return c.submit(ctx, input)
}

func (c *Client) RefreshModelCatalog(ctx context.Context, input contracts.RefreshModelCatalog) error {
	return c.submit(ctx, input)
}

func (c *Client) RenameDevice(ctx context.Context, input contracts.RenameDevice) error {
	return c.submit(ctx, input)
}

func (c *Client) ChangeBackground(ctx context.Context, input contracts.ChangeBackground) error {
	return c.submit(ctx, input)
}

func (c *Client) EditAutomation(ctx context.Context, input contracts.EditAutomation) error {
	return c.submit(ctx, input)
}

func (c *Client) EditBoard(ctx context.Context, input contracts.EditBoard) error {
	return c.submit(ctx, input)
}

func (c *Client) EditLegion(ctx context.Context, input contracts.EditLegion) error {
	return c.submit(ctx, input)
}

func (c *Client) EditMemory(ctx context.Context, input contracts.EditMemory) error {
	return c.submit(ctx, input)
}

func (c *Client) RefreshResources(ctx context.Context, input contracts.RefreshResources) error {
	return c.submit(ctx, input)
}

func (c *Client) EditResource(ctx context.Context, input contracts.EditResource) error {
	return c.submit(ctx, input)
}

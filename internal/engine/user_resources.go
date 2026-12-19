package engine

import (
	"context"
	"errors"
	"gcode/internal/storage"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/resources"
)

func (e *Engine) refreshResourcesLocked(command contracts.RefreshResources) error {
	otherwise := e.fileAgentsCWD
	if command.Action == contracts.ListFileAgents || command.SessionID == "" && command.ProjectID == "" {
		otherwise = ""
	}
	cwd := e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, otherwise)
	return e.updateResourcesLocked(cwd, command.Action == contracts.ListResources, nil)
}

func (e *Engine) editResourceLocked(command contracts.EditResource) error {
	cwd := e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, e.fileAgentsCWD)
	if command.Path != "" && (command.Action == contracts.SaveMCP || command.Action == contracts.DeleteMCP || command.Action == contracts.TestMCP || command.Action == contracts.ToggleMCP) {
		cwd = e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, "")
		if cwd == "" || command.Path != e.servers.Project.ProjectPath() || cwd != e.fileAgentsCWD {
			return errors.New("select the trusted MCP project again")
		}
	}
	if command.Action == contracts.TestMCP {
		return e.startMCPTestLocked(command.ID, command.Path)
	}
	return e.updateResourcesLocked(cwd, false, &command)
}

func (e *Engine) updateResourcesLocked(cwd string, reset bool, command *contracts.EditResource) error {
	var servers resources.Servers
	var state contracts.UserResourceState
	previous := e.state.UserResources
	err := e.withStateUnlocked(true, func() error {
		var err error
		servers, state, err = resources.Refresh(e.storage.ConfigDirectory(), cwd, command, previous, reset)
		return err
	})
	if err != nil {
		return err
	}
	e.servers, e.state.UserResources, e.fileAgentsCWD = servers, state, cwd
	e.state.UserResources.FileAgents = e.fileSubagentProjectionLocked()
	e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
	return nil
}

func (e *Engine) startMCPTestLocked(serverID, project string) error {
	check, err := e.servers.BeginCheck(&e.state.UserResources, serverID, project, time.Now())
	if err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
	root, rootID := e.storage.ConfigDirectory(), e.storage.ActiveRootID()
	e.wg.Go(func() {
		ctx, cancel := context.WithTimeout(e.background, 20*time.Second)
		defer cancel()
		var result contracts.MCPTestResult
		env, err := e.storage.ProcessEnvironment(rootID, "mcp-test-"+storage.NewShortID())
		if err == nil {
			result, err = check.Run(ctx, root, env)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.closed && check.Finish(e.servers, &e.state.UserResources, result, err) {
			e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
		}
	})
	return nil
}

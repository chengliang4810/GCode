package desktop

import (
	"encoding/json"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/legion"
	"gcode/internal/storage"
	"github.com/egoist/mygo/ui"
)

func TestLegionLiveSessionStatus(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Status project"},
	})
	id := desktopSnapshot(t, core).Projects[0].ID
	desktopExecute(t, core, contracts.CreateSession{ProjectID: id, Name: "Plan release"})
	app.apply(desktopSnapshot(t, core))
	session := &app.state.Sessions[0]
	service, err := legion.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	members := contracts.DefaultLegionMembers(contracts.LegionLight)
	members[0].Name = "Lead"
	if err := service.Edit(contracts.EditLegion{
		Action: contracts.LegionCreateSquad, ProjectID: id, Name: "Plan team",
		Template: contracts.LegionLight, Members: members,
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.Edit(contracts.EditLegion{
		Action: contracts.LegionDeploy, SquadID: service.Snapshot().Squads[0].ID, Task: "Plan release",
	}); err != nil {
		t.Fatal(err)
	}
	job, ok, err := service.Claim()
	if err != nil || !ok {
		t.Fatalf("claim: %t %v", ok, err)
	}
	if err := service.Started(job.JobID, session.ID); err != nil {
		t.Fatal(err)
	}
	app.state.Legion = service.Snapshot()
	session.Status = contracts.Working
	tt := legionTester(t, app, 560, 680)
	if !tt.HasExactText("Running") {
		t.Fatalf("missing job activity: %v", tt.Texts())
	}
	session.Status = contracts.AwaitingInput
	app.publishPaneSessionUpdates()
	tt.Frame()
	if !tt.HasExactText("Awaiting input") || tt.HasExactText("Running") {
		t.Fatalf("session update did not reach the job: %v", tt.Texts())
	}
	app.state.Sessions = nil
	app.publishPaneSessionUpdates()
	tt.Frame()
	if action, ok := tt.AccessByRole(ui.RoleButton, "Open conversation Lead  Plan (Round 1)"); !ok || !action.Disabled {
		t.Fatal("deleted session link remained active")
	}
}

func TestLegionOperationDecisions(t *testing.T) {
	for _, action := range []string{"approve-plan", "revise-plan", "rework-engineer", "accept"} {
		t.Run(action, func(t *testing.T) {
			core := desktopCore(t)
			desktopExecute(t, core, contracts.CreateProject{
				ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Workspace"},
			})
			snapshot := desktopSnapshot(t, core)
			root, projectID := snapshot.Runtime.ConfigDirectory, snapshot.Projects[0].ID
			var sessions []string
			for _, name := range []string{"Scout", "Plan", "Build", "Docs", "Review", "Result"} {
				desktopExecute(t, core, contracts.CreateSession{ProjectID: projectID, Name: name})
				sessions = append(sessions, desktopSnapshot(t, core).Sessions[0].ID)
			}
			desktopExecute(t, core, contracts.EditLegion{
				Action: contracts.LegionCreateSquad, ProjectID: projectID, Name: "Delivery", Template: contracts.LegionStandard,
			})
			squad := desktopSnapshot(t, core).Legion.Squads[0]
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}

			// Drive the durable service up to a human decision, then reopen the host.
			service, err := legion.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.Edit(contracts.EditLegion{
				Action: contracts.LegionDeploy, SquadID: squad.ID, Task: "Ship the release",
			}); err != nil {
				t.Fatal(err)
			}
			finish := func(stage contracts.LegionStage, output string) {
				t.Helper()
				job, ok, err := service.Claim()
				if err != nil || !ok || job.Stage != stage {
					t.Fatalf("claim %s: %+v %v", stage, job, err)
				}
				if err := service.Started(job.JobID, sessions[0]); err != nil {
					t.Fatal(err)
				}
				sessions = sessions[1:]
				if err := service.Finish(job.JobID, output, nil); err != nil {
					t.Fatal(err)
				}
			}
			alpha, bravo := squad.Members[2].ID, squad.Members[3].ID
			plan, err := json.Marshal(map[string]any{
				"plan": "Separate the implementation and documentation",
				"assignments": []contracts.LegionAssignment{
					{MemberID: alpha, Task: "Implement storage", Paths: []string{"internal/storage"}},
					{MemberID: bravo, Task: "Document storage", Paths: []string{"docs"}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			finish(contracts.LegionScouting, "Located the persistence layer")
			finish(contracts.LegionPlanning, string(plan))
			opID := service.Snapshot().Operations[0].ID
			if action == "rework-engineer" || action == "accept" {
				if err := service.Edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: opID}); err != nil {
					t.Fatal(err)
				}
				finish(contracts.LegionImplementing, "Storage tests passed")
				finish(contracts.LegionImplementing, "Guide updated")
				if action == "rework-engineer" {
					finish(contracts.LegionReviewing, `{"approved":false,"review":"Cover restart scenarios"}`)
				} else {
					finish(contracts.LegionReviewing, `{"approved":true,"review":"Verified restart scenarios"}`)
					finish(contracts.LegionFinalizing, "All release checks passed")
				}
			}
			store, err := storage.Open(storage.Options{Directory: root})
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := host.Open(host.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = reopened.Close() })
			app, _ := settingsAppForCore(t, reopened)
			tt := legionTester(t, app, 1080, 980)
			click := func(label string) { t.Helper(); clickLegion(t, tt, label) }
			if !tt.HasText("Implement storage") || !tt.HasText("docs") || !tt.HasText("Document storage") {
				t.Fatalf("missing restored assignments: %v", tt.Texts())
			}
			switch action {
			case "approve-plan":
				if !tt.HasText("Awaiting plan approval") || tt.HasExactText("Accept") {
					t.Fatalf("wrong actions before implementation: %v", tt.Texts())
				}
				click("Approve plan")
				op := desktopSnapshot(t, reopened).Legion.Operations[0]
				if len(op.Jobs) != 4 || op.Jobs[2].MemberID != alpha || op.Jobs[3].MemberID != bravo {
					t.Fatalf("plan approval did not queue both assignments: %+v", op.Jobs)
				}
			case "revise-plan", "rework-engineer":
				if tt.HasExactText("Accept") {
					t.Fatal("review or plan approval was bypassed")
				}
				click("Request rework")
				click("Send feedback")
				if !tt.HasText("Describe what needs to change.") {
					t.Fatal("missing feedback was submitted")
				}
				if action == "rework-engineer" {
					if !tt.HasText("Cover restart scenarios") {
						t.Fatal("review output was lost")
					}
					click("Assign rework to")
					click("Bravo")
				} else if !tt.HasText("The commander will revise the plan.") || tt.HasText("Assign rework to") {
					t.Fatal("plan revisions must only go to the commander")
				}
				click("Rework feedback")
				tt.Type("Document restarts")
				click("Send feedback")
				op := desktopSnapshot(t, reopened).Legion.Operations[0]
				last := op.Jobs[len(op.Jobs)-1]
				if op.Feedback != "Document restarts" || last.Feedback != op.Feedback {
					t.Fatalf("feedback not persisted: %+v", op)
				}
				if action == "revise-plan" && (last.MemberID != squad.Members[0].ID || last.Stage != contracts.LegionPlanning) {
					t.Fatalf("wrong plan recipient: %+v", last)
				}
				if action == "rework-engineer" && (last.MemberID != bravo || last.Round != 2 || len(op.Jobs) != 6) {
					t.Fatalf("wrong rework target or round: %+v", op.Jobs)
				}
			case "accept":
				captureFrostEvidence(t, tt, "legion_qa_acceptance")
				if !tt.HasText("All release checks passed") || !tt.HasText("Verified restart scenarios") {
					t.Fatalf("missing review or summary: %v", tt.Texts())
				}
				click("Accept")
				state := desktopSnapshot(t, reopened).Legion
				if state.Operations[0].Stage != contracts.LegionAccepted || state.Squads[0].Stats.Wins != 1 ||
					!app.legionUI.history || app.legionUI.historyID != opID || tt.HasExactText("Accept") {
					t.Fatalf("acceptance or history selection failed: %v", tt.Texts())
				}
				click("Alpha  Implementation (Round 1)")
				app.legionUI.refreshPage()
				tt.Frame()
				if !tt.HasText("Storage tests passed") {
					t.Fatalf("job details lost during refresh: %v", tt.Texts())
				}
				tt.SetLocale(i18n.Native(i18n.Chinese))
				tt.Frame()
				captureFrostEvidence(t, tt, "legion_qa_history_zh")
				if !tt.HasExactText("军团") || !tt.HasText("已验收") || !tt.HasText("任务分工") || !tt.HasText("All release checks passed") {
					t.Fatalf("localized history lost results: %v", tt.Texts())
				}
				tt.SetLocale(i18n.Native(i18n.English))
				tt.Frame()
				click("Open conversation Alpha  Implementation (Round 1)")
				if app.route != "chat" || app.sessionID != state.Operations[0].Jobs[2].SessionID {
					t.Fatalf("wrong session: %s %s", app.route, app.sessionID)
				}
			}
		})
	}
}

package contracts

import "testing"

func TestCheckoutPlanValidateVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		plan    CheckoutPlan
		wantErr bool
	}{
		{name: "current without a reported branch", plan: CheckoutPlan{Kind: CheckoutCurrent}},
		{name: "current with branch", plan: CheckoutPlan{Kind: CheckoutCurrent, Branch: "main"}},
		{name: "reuse existing worktree", plan: CheckoutPlan{Kind: CheckoutReuse, Path: "/wt/topic", Branch: "topic"}},
		{name: "reuse with known identity", plan: CheckoutPlan{Kind: CheckoutReuse, Path: "/wt/topic", Branch: "topic", WorktreeID: "wt-topic"}},
		{name: "new with base", plan: CheckoutPlan{Kind: CheckoutNew, Base: "main"}},
		{name: "new with unloaded refs uses HEAD", plan: CheckoutPlan{Kind: CheckoutNew}},
		{name: "missing kind", plan: CheckoutPlan{}, wantErr: true},
		{name: "unknown kind", plan: CheckoutPlan{Kind: "other"}, wantErr: true},
		{name: "current cannot specify new base", plan: CheckoutPlan{Kind: CheckoutCurrent, Base: "main"}, wantErr: true},
		{name: "current cannot override cwd", plan: CheckoutPlan{Kind: CheckoutCurrent, Path: "/wt/topic"}, wantErr: true},
		{name: "current cannot select worktree identity", plan: CheckoutPlan{Kind: CheckoutCurrent, WorktreeID: "wt-topic"}, wantErr: true},
		{name: "reuse requires path", plan: CheckoutPlan{Kind: CheckoutReuse, Branch: "topic"}, wantErr: true},
		{name: "reuse requires branch", plan: CheckoutPlan{Kind: CheckoutReuse, Path: "/wt/topic"}, wantErr: true},
		{name: "reuse cannot create from base", plan: CheckoutPlan{Kind: CheckoutReuse, Path: "/wt/topic", Branch: "topic", Base: "main"}, wantErr: true},
		{name: "new branch comes from host", plan: CheckoutPlan{Kind: CheckoutNew, Branch: "already-created"}, wantErr: true},
		{name: "new cannot reuse path", plan: CheckoutPlan{Kind: CheckoutNew, Path: "/wt/topic"}, wantErr: true},
		{name: "new cannot reuse identity", plan: CheckoutPlan{Kind: CheckoutNew, WorktreeID: "wt-topic"}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if err := test.plan.Validate(); (err != nil) != test.wantErr {
				t.Fatalf("Validate(%+v) = %v, want error %v", test.plan, err, test.wantErr)
			}
		})
	}
}

func TestComposerFooterCommandCloneOwnsNestedPayloads(t *testing.T) {
	t.Parallel()
	t.Run("git request", func(t *testing.T) {
		t.Parallel()
		scope := RepoRefScope{ProjectID: "project", TargetID: "host", RepoPath: "/repo"}
		original := ChangeGitRef{Action: GitListRefs, Git: &GitRequest{Scope: scope, Force: true}}
		frozen := original.Clone()
		if frozen.Git == original.Git {
			t.Fatal("cloned git command shares mutable request")
		}
		original.Git.Force = false
		original.Git.Scope.TargetID = "changed-by-caller"
		if !frozen.Git.Force || frozen.Git.Scope != scope {
			t.Fatalf("caller mutation reached frozen command: %+v", frozen.Git)
		}
		frozen.Git.Ref = "worker-ref"
		if original.Git.Ref != "" {
			t.Fatal("worker mutation reached caller command")
		}
	})
	t.Run("send request and checkout plan", func(t *testing.T) {
		t.Parallel()
		original := SendMessage{Text: "Start", Checkout: &CheckoutPlan{Kind: CheckoutNew, Base: "main"}}
		frozen := original.Clone()
		if frozen.Checkout == original.Checkout {
			t.Fatal("cloned send command shares mutable request or checkout plan")
		}
		original.Text, original.Checkout.Base = "Caller edit", "caller-base"
		if frozen.Text != "Start" || frozen.Checkout.Base != "main" {
			t.Fatalf("caller mutation reached frozen send: %+v", frozen)
		}
		frozen.Text, frozen.Checkout.Kind = "Worker edit", CheckoutCurrent
		if original.Text != "Caller edit" || original.Checkout.Kind != CheckoutNew {
			t.Fatal("worker mutation reached caller send")
		}
	})
	t.Run("branch checkout plan", func(t *testing.T) {
		t.Parallel()
		original := ForkSession{Action: ForkBranch, SessionID: "parent", Checkout: &CheckoutPlan{Kind: CheckoutNew, Base: "main"}}
		frozen := original.Clone()
		if frozen.Checkout == original.Checkout {
			t.Fatal("cloned branch command shares its checkout plan")
		}
		original.Checkout.Base = "caller-base"
		if frozen.Checkout.Base != "main" {
			t.Fatalf("caller mutation reached frozen branch: %+v", frozen.Checkout)
		}
		frozen.Checkout.Kind = CheckoutCurrent
		if original.Checkout.Kind != CheckoutNew {
			t.Fatal("worker mutation reached caller branch")
		}
	})
}

func TestComposerFooterCommandValidateTypedPayloads(t *testing.T) {
	t.Parallel()
	scope := RepoRefScope{ProjectID: "project", TargetID: "host", RepoPath: "/repo"}
	for _, test := range []struct {
		name    string
		command interface{ Validate() error }
		wantErr bool
	}{
		{name: "list refs", command: ChangeGitRef{Action: GitListRefs, Git: &GitRequest{Scope: scope, Force: true}}},
		{name: "switch local ref", command: ChangeGitRef{Action: GitSwitchRef, Git: &GitRequest{Scope: scope, Ref: "topic"}}},
		{name: "send unresolved new worktree base", command: SendMessage{Checkout: &CheckoutPlan{Kind: CheckoutNew}}},
		{name: "list missing payload", command: ChangeGitRef{Action: GitListRefs}, wantErr: true},
		{name: "switch missing payload", command: ChangeGitRef{Action: GitSwitchRef}, wantErr: true},
		{name: "list missing scope", command: ChangeGitRef{Action: GitListRefs, Git: &GitRequest{}}, wantErr: true},
		{name: "list cannot carry ref", command: ChangeGitRef{Action: GitListRefs, Git: &GitRequest{Scope: scope, Ref: "topic"}}, wantErr: true},
		{name: "switch requires ref", command: ChangeGitRef{Action: GitSwitchRef, Git: &GitRequest{Scope: scope}}, wantErr: true},
		{name: "switch rejects blank ref", command: ChangeGitRef{Action: GitSwitchRef, Git: &GitRequest{Scope: scope, Ref: " \t"}}, wantErr: true},
		{name: "send rejects invalid checkout variant", command: SendMessage{Checkout: &CheckoutPlan{Kind: CheckoutNew, Path: "/wt/old"}}, wantErr: true},
		{name: "branch in a new worktree", command: ForkSession{Action: ForkBranch, SessionID: "parent", Checkout: &CheckoutPlan{Kind: CheckoutNew, Base: "main"}}},
		{name: "branch in an existing checkout", command: ForkSession{Action: ForkBranch, SessionID: "parent", Checkout: &CheckoutPlan{Kind: CheckoutCurrent}}, wantErr: true},
		{name: "branch without parent", command: ForkSession{Action: ForkBranch, Checkout: &CheckoutPlan{Kind: CheckoutNew}}, wantErr: true},
		{name: "checkout payload on side chat", command: ForkSession{Action: ForkSideChat, SessionID: "parent", Checkout: &CheckoutPlan{Kind: CheckoutNew}}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if err := test.command.Validate(); (err != nil) != test.wantErr {
				t.Fatalf("Validate(%+v) = %v, want error %v", test.command, err, test.wantErr)
			}
		})
	}
}

func TestRepoScopeKeySeparatesEscapedIDsAndPaths(t *testing.T) {
	seen := make(map[string]bool)
	for _, scope := range []RepoRefScope{
		{ProjectID: "p/a", TargetID: "b", RepoPath: "c/d"},
		{ProjectID: "p", TargetID: "a/b", RepoPath: "c/d"},
		{ProjectID: "p", TargetID: "a", RepoPath: "b/c/d"},
		{ProjectID: "p%2Fa", TargetID: "b", RepoPath: "c/d"},
	} {
		if key := scope.Key(); seen[key] {
			t.Fatalf("repository key collision: %q", key)
		} else {
			seen[key] = true
		}
	}
}

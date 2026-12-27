package desktop

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func runDesktopGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", root, "-c", "user.name=Local", "-c", "user.email=local@example.invalid", "-c", "commit.gpgSign=false", "-c", "core.hooksPath=" + filepath.Join(root, "hooks")}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, output)
	}
}

func initDesktopRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runDesktopGit(t, root, "init", "-b", "main")
	runDesktopGit(t, root, "commit", "--allow-empty", "-m", "Start")
	return root
}

func footerGitTestApp(t *testing.T) *App {
	t.Helper()
	root := initDesktopRepo(t)
	runDesktopGit(t, root, "switch", "-c", "feature/search")
	if err := os.WriteFile(filepath.Join(root, "search.txt"), []byte("search"), 0600); err != nil {
		t.Fatal(err)
	}
	runDesktopGit(t, root, "add", "search.txt")
	runDesktopGit(t, root, "commit", "-m", "Search")
	runDesktopGit(t, root, "switch", "main")
	runDesktopGit(t, root, "worktree", "add", "-b", "feature/parallel", filepath.Join(t.TempDir(), "parallel"))
	return gitProjectApp(t, root)
}

func gitProjectApp(t *testing.T, root string) *App {
	t.Helper()
	a := projectApp(t, root, completeChat)
	if !a.state.Projects[0].GitDetected {
		a.apply(awaitDesktopSnapshot(t, a.service, "", func(s contracts.Snapshot) bool { return s.Projects[0].GitDetected }))
		a.ensureComposerFooterRefs(false)
	}
	settleGit(t, a)
	return a
}

func dirtyGitApp(t *testing.T) *App {
	t.Helper()
	a := footerGitTestApp(t)
	if err := os.WriteFile(filepath.Join(a.state.Projects[0].Path, "search.txt"), []byte("local content"), 0600); err != nil {
		t.Fatal(err)
	}
	return a
}

func settleGit(t *testing.T, a *App) {
	t.Helper()
	key := a.footerGit.Scope.Key()
	for {
		state := awaitDesktopSnapshot(t, a.service, a.sessionID, func(s contracts.Snapshot) bool {
			refs := s.RepoRefs[key]
			return refs.State != "" && refs.State != contracts.LoadLoading && refs.Switching == ""
		})
		a.apply(state)
		_, _, _ = a.syncComposerFooterGit()
		a.footerGit.refreshRefView()
		current := a.state.RepoRefs[key]
		if current.State != contracts.LoadLoading && current.Switching == "" {
			return
		}
	}
}

func parallelTree(t *testing.T, a *App) contracts.Worktree {
	t.Helper()
	for _, tree := range a.state.Projects[0].Worktrees {
		if tree.Branch == "feature/parallel" {
			return tree
		}
	}
	t.Fatal("missing second worktree")
	return contracts.Worktree{}
}

func footerGitTester(a *App) *ui.Tester {
	return ui.NewTester(func() {
		c := ui.Current()
		a.palette = design.Palette("gcode-dark", true)
		c.SetTheme(a.palette.UI())
		c.Root().Style(style.Font("Geist"), style.FontSize(13), style.TextColor(a.palette.Text))
		design.ApplyReferenceTypography()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Justify(style.End)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(24), style.Align(style.Center)).Children(func() {
				a.composerFooterGit()
			})
		})
	}, 840, 560)
}

func footerGitClick(t *testing.T, a *App, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if a.jobs == nil && a.footerGit.Scope.Valid() {
		resource := a.state.RepoRefs[a.footerGit.Scope.Key()]
		if resource.State == contracts.LoadLoading || resource.Switching != "" {
			settleGit(t, a)
			tt.Advance(350 * time.Millisecond)
			tt.Frame()
		}
	}
}

func applyFooterRefs(a *App, scope contracts.RepoRefScope, refs contracts.RepoRefs) {
	snapshot := a.state
	snapshot.Revision++
	snapshot.RepoRefs = maps.Clone(snapshot.RepoRefs)
	snapshot.RepoRefs[scope.Key()] = refs
	a.apply(snapshot)
}

func TestComposerFooterNewWorktreeCheckboxAndSend(t *testing.T) {
	a := footerGitTestApp(t)
	initial := len(a.state.Projects[0].Worktrees)
	tt := ui.NewTester(a.View, 1320, 880)
	checkout, ok := tt.Find("New worktree")
	if !ok {
		t.Fatal("new-worktree checkbox is missing")
	}
	ref, _ := tt.Find("Select ref")
	base := float32(a.state.Settings.Appearance.FontSize)
	if base <= 0 {
		base = design.UIFontSize
	}
	wantHeight := max(float32(20), (design.TextBase+base-design.UIFontSize)*1.5)
	if ref.X+ref.W > checkout.X || ref.H != wantHeight {
		t.Fatalf("branch must precede the checkbox: checkbox=%+v ref=%+v wantHeight=%g", checkout, ref, wantHeight)
	}
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/search")
	footerGitClick(t, a, tt, "New worktree")
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutNew || plan.Base != "feature/search" {
		t.Fatalf("checking new worktree lost the previously selected branch: %+v", plan)
	}
	tt.Key(0, ui.KeySpace)
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutCurrent || plan.Branch != "feature/search" {
		t.Fatalf("keyboard uncheck lost the current checkout or branch: %+v", plan)
	}
	tt.Key(0, ui.KeySpace)
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/parallel")
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutNew || plan.Base != "feature/parallel" {
		t.Fatalf("selecting an occupied branch cleared the new-worktree checkbox: %+v", plan)
	}
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/search")
	if a.state.Projects[0].Branch != "feature/search" {
		t.Fatal("choosing a new-worktree base switched the current checkout")
	}
	footerGitClick(t, a, tt, "Message")
	tt.Type("Create a fresh checkout from the chosen base")
	tt.Key(0, ui.KeyEnter)
	session := a.currentSession()
	if session.ID == "" || session.WorktreeID == "" || session.CWD == a.state.Projects[0].Path || session.SourceContext == nil {
		t.Fatalf("send did not bind authoritative new checkout: %+v error=%s", session, a.errorText)
	}
	if len(a.state.Projects[0].Worktrees) != initial+1 {
		t.Fatal("New worktree reused an existing last item")
	}
	var checkoutPath string
	for _, tree := range a.state.Projects[0].Worktrees {
		if tree.ID == session.WorktreeID {
			checkoutPath = tree.Path
			if tree.BaseRef != "feature/search" {
				t.Fatalf("worktree base = %q", tree.BaseRef)
			}
		}
	}
	actual, err := os.Stat(session.CWD)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := os.Stat(checkoutPath)
	if err != nil || !os.SameFile(actual, registered) {
		t.Fatalf("worktree %q and session directory %q differ: %v", checkoutPath, session.CWD, err)
	}
	if _, ok := tt.Find("New worktree"); ok {
		t.Fatal("created session still exposes an editable checkout")
	}
}

func TestComposerFooterCurrentRefPreservesProjectDirectory(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	a.state.Projects[0].Path += "/selected-subdirectory"
	_, _, git := a.syncComposerFooterGit()
	if !git {
		t.Fatal("fixture lost Git detection")
	}
	scope := a.footerGit.Scope
	a.state.RepoRefs[scope.Key()] = contracts.RepoRefs{
		Scope: scope, State: contracts.LoadReady,
		Rows: []contracts.RepoRef{
			{Name: "main", Current: true, WorktreePath: "/repository"},
		},
	}
	plan := a.composerFooterCheckoutPlan()
	if plan == nil || plan.Kind != contracts.CheckoutCurrent || plan.Path != "" || plan.Branch != "" {
		t.Fatalf("current ref would replace the selected project directory: %+v", plan)
	}
	a.pickComposerFooterRef(a.state.RepoRefs[scope.Key()].Rows[0])
	if plan := a.composerFooterCheckoutPlan(); plan.Branch != "main" {
		t.Fatalf("explicit branch selection lost its validation: %+v", plan)
	}
	a.state.Projects[0].GitDetected = false
	if plan := a.composerFooterCheckoutPlan(); plan != nil {
		t.Fatalf("non-Git project supplied a checkout plan: %+v", plan)
	}
}

func TestComposerFooterCheckboxLayoutAndSelection(t *testing.T) {
	a := footerGitTestApp(t)
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{900, 1320} {
			t.Run(fmt.Sprintf("%s/%d", appearance, width), func(t *testing.T) {
				a.state.Settings.Appearance.Mode = appearance
				tt := ui.NewTester(a.View, float32(width), 880)
				defer tt.Close()
				ref, refOK := tt.Find("Select ref")
				checkbox, checkOK := tt.Find("New worktree")
				if !refOK || !checkOK || ref.X+ref.W > checkbox.X || checkbox.X+checkbox.W > float32(width) {
					t.Fatalf("branch/checkbox layout is clipped or reordered: ref=%+v checkbox=%+v", ref, checkbox)
				}
				if ref.H != checkbox.H || ref.Y != checkbox.Y {
					t.Fatalf("branch and checkbox must share a height and baseline: ref=%+v checkbox=%+v", ref, checkbox)
				}
				if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutCurrent {
					t.Fatalf("unchecked default must use the current checkout: %+v", plan)
				}
				footerGitClick(t, a, tt, "New worktree")
				if checked, ok := tt.Find("New worktree"); !ok || checked != checkbox {
					t.Fatalf("checking the worktree changed footer geometry: before=%+v after=%+v", checkbox, checked)
				}
				footerGitClick(t, a, tt, "New worktree")
			})
		}
	}
	tt := ui.NewTester(a.View, 900, 880)
	defer tt.Close()
	footerGitClick(t, a, tt, "New worktree")
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/search")
	if a.state.Projects[0].Branch != "main" {
		t.Fatal("changing the checked worktree's base switched the project")
	}
	footerGitClick(t, a, tt, "New worktree")
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutCurrent || plan.Branch != "feature/search" || a.state.Projects[0].Branch != plan.Branch {
		t.Fatalf("unchecking must retain and switch to the selected branch: %+v", plan)
	}
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/parallel")
	footerGitClick(t, a, tt, "New worktree")
	footerGitClick(t, a, tt, "New worktree")
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutReuse || plan.Branch != "feature/parallel" {
		t.Fatalf("unchecking an occupied branch must reuse its existing worktree: %+v", plan)
	}
}

func TestComposerFooterReuseWorktreeAndCopySessionBranch(t *testing.T) {
	a := footerGitTestApp(t)
	initial := len(a.state.Projects[0].Worktrees)
	tt := ui.NewTester(a.View, 1320, 880)
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/parallel")
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutReuse || plan.Path != parallelTree(t, a).Path {
		t.Fatalf("worktree ref did not create typed reuse plan: %+v", plan)
	}
	footerGitClick(t, a, tt, "Message")
	tt.Type("Use the existing checkout")
	tt.Key(0, ui.KeyEnter)
	session := a.currentSession()
	if session.CWD != parallelTree(t, a).Path || session.WorktreeID != parallelTree(t, a).ID || len(a.state.Projects[0].Worktrees) != initial {
		t.Fatalf("reuse created or moved checkout: %+v", session)
	}
	if _, ok := tt.Find("Session checkout"); !ok || !tt.HasText("Worktree") {
		t.Fatal("readonly session did not project cwd-derived worktree kind")
	}
	footerGitClick(t, a, tt, "Copy branch")
	if got := tt.Clipboard(); got != session.Branch || got == "" {
		t.Fatalf("clipboard = %q, want branch %q", got, session.Branch)
	}
	a.pickComposerFooterCheckout(contracts.CheckoutNew)
	a.pickComposerFooterRef(contracts.RepoRef{Name: "main", Current: true})
	if a.composerFooterCheckoutPlan() != nil || a.currentSession().CWD != session.CWD {
		t.Fatal("existing session admitted a draft checkout plan")
	}
	a.sessionID = "row-not-yet-arrived"
	if a.composerFooterCheckoutPlan() != nil {
		t.Fatal("selected session ID without a row became a new checkout")
	}
}

func TestComposerFooterRefSwitchErrorRetainsMenuAndRetry(t *testing.T) {
	a := dirtyGitApp(t)
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/search")
	if !a.footerGit.RefOpen || a.footerGit.SwitchError == "" || a.footerGit.Branch != "" || a.errorText != "" {
		t.Fatalf("failed switch lost menu/old ref or leaked error: %+v", a.footerGit)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), strings.Split(a.footerGit.SwitchError, "\n")[0]) || a.state.Projects[0].Branch != "main" {
		t.Fatalf("switch failure branch=%q error=%q rendered=%v", a.state.Projects[0].Branch, a.footerGit.SwitchError, tt.Texts())
	}
	footerGitClick(t, a, tt, "Ref main")
	if a.footerGit.RefOpen || a.footerGit.SwitchError != "" {
		t.Fatal("a subsequent current-ref selection did not recover")
	}

	errApp := footerGitTestApp(t)
	if err := os.Rename(filepath.Join(errApp.state.Projects[0].Path, ".git"), filepath.Join(errApp.state.Projects[0].Path, "hidden")); err != nil {
		t.Fatal(err)
	}
	errTester := footerGitTester(errApp)
	footerGitClick(t, errApp, errTester, "Select ref")
	resource := errApp.state.RepoRefs[errApp.footerGit.Scope.Key()]
	if _, ok := errTester.Find("Retry refs"); !ok || resource.State != contracts.LoadError || resource.Error == "" || !errTester.HasText(resource.Error) {
		t.Fatalf("missing explicit retry for %q: %+v", resource.Error, errTester.Texts())
	}
}

func TestComposerFooterRefPickerThirdRowIsMouseReachableAt900x600(t *testing.T) {
	root := initDesktopRepo(t)
	runDesktopGit(t, root, "branch", "topic/a")
	runDesktopGit(t, root, "branch", "topic/b")
	a := gitProjectApp(t, root)
	tt := ui.NewTester(a.View, 900, 600)
	defer tt.Close()
	tt.SetLocale(i18n.Native(a.state.Settings.General.Language))
	if err := tt.Click(a.t("Select ref")); err != nil {
		t.Fatal(err)
	}

	settleGit(t, a)
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	rows := a.state.RepoRefs[a.footerGit.Scope.Key()].Rows
	if len(rows) != 3 || rows[2].Current {
		t.Fatalf("need three branches with a switchable third row, got %+v", rows)
	}
	target := rows[2].Name
	third, ok := tt.Find(a.t("Ref ") + target)
	if !ok || third.W <= 0 || third.H <= 0 {
		t.Fatalf("third branch is not mouse reachable at 900x600: rect=%+v texts=%v", third, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: third.X + third.W/2, Y: third.Y + third.H/2})
	settleGit(t, a)
	if a.footerGit.RefOpen || a.state.Projects[0].Branch != target {
		t.Fatalf("third-row click did not switch to %q: branch=%q error=%q", target, a.state.Projects[0].Branch, a.footerGit.SwitchError)
	}
}

func TestComposerFooterUncheckSwitchFailureKeepsActualBranch(t *testing.T) {
	a := dirtyGitApp(t)
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "New worktree")
	footerGitClick(t, a, tt, "Select ref")
	footerGitClick(t, a, tt, "Ref feature/search")
	footerGitClick(t, a, tt, "New worktree")
	if !a.footerGit.RefOpen || a.footerGit.SwitchError == "" || a.state.Projects[0].Branch != "main" {
		t.Fatalf("failed uncheck switch lost its error or changed the checkout: %+v", a.footerGit)
	}
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutCurrent || plan.Branch != "" {
		t.Fatalf("failed uncheck switch pinned a branch that was not checked out: %+v", plan)
	}
}

func TestComposerFooterRejectedLoadDoesNotRetryEveryFrame(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	scope := a.footerGit.Scope
	delete(a.state.RepoRefs, scope.Key())
	a.footerGit.Requested = false
	if err := a.service.Close(); err != nil {
		t.Fatal(err)
	}
	tt := footerGitTester(a)
	sequence := a.footerGit.Sequence
	for range 4 {
		tt.Frame()
	}
	if a.footerGit.RefError == "" || a.footerGit.Sequence != sequence {
		t.Fatalf("request was retried after rejection: %+v", a.footerGit)
	}
}

func TestComposerFooterRefreshesSavedRefsOnEntryAndEveryOpen(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	a.footerGit.Requested = false
	scope := a.footerGit.Scope.Key()
	before := a.state.RepoRefs[scope].Generation
	tt := footerGitTester(a)
	expectRefresh := func() {
		t.Helper()
		settleGit(t, a)
		tt.Frame()
		generation := a.state.RepoRefs[scope].Generation
		if generation <= before {
			t.Fatalf("stale refs generation %d, previous %d", generation, before)
		}
		before = generation
	}
	expectRefresh()
	for range 3 {
		tt.Frame()
	}
	if a.state.RepoRefs[scope].Generation != before {
		t.Fatal("redraw requested refs unnecessarily")
	}
	footerGitClick(t, a, tt, "Select ref")
	expectRefresh()
	tt.Key(0, ui.KeyEscape)
	footerGitClick(t, a, tt, "Select ref")
	expectRefresh()
	footerGitClick(t, a, tt, "Ref main")
	if a.footerGit.Branch != "main" {
		t.Fatal("explicit ref choice was not recorded")
	}
	a.newConversation()
	tt.Frame()
	expectRefresh()
	if a.footerGit.Branch != "" {
		t.Fatal("new draft retained pinned branch")
	}
}

func TestComposerFooterRefreshDoesNotDuplicateInFlightOperation(t *testing.T) {
	root := initDesktopRepo(t)
	for _, switching := range []bool{false, true} {
		t.Run(fmt.Sprint(switching), func(t *testing.T) {
			a := gitProjectApp(t, root)
			holdDesktopJobs(t, a)
			scope := a.footerGit.Scope
			resource := a.state.RepoRefs[scope.Key()]
			resource.State = contracts.LoadLoading
			if switching {
				resource.State, resource.Switching = contracts.LoadReady, "topic"
			}
			a.state.RepoRefs[scope.Key()] = resource
			a.footerGit.Requested = false
			a.ensureComposerFooterRefs(false)
			a.ensureComposerFooterRefs(true)
			if len(a.jobs) != 0 {
				t.Fatal("opening a picker duplicated an active repository operation")
			}
		})
	}
}

func TestComposerFooterRefreshWaitsForQueuedRequestSnapshot(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	a.jobs = make(chan appJob, 128)
	defer func() { a.jobs = nil }()
	a.footerGit.Requested = false
	a.ensureComposerFooterRefs(false)
	command := <-a.jobs
	a.ensureComposerFooterRefs(true)
	if len(a.jobs) != 0 {
		t.Fatal("menu open duplicated a refresh still waiting in the service queue")
	}
	a.finishDispatchedCommand(command, nil)
	a.ensureComposerFooterRefs(true)
	if len(a.jobs) != 0 {
		t.Fatal("command receipt was mistaken for an updated repository snapshot")
	}
	resource := a.state.RepoRefs[a.footerGit.Scope.Key()]
	resource.Generation++
	resource.State = contracts.LoadLoading
	a.state.RepoRefs[a.footerGit.Scope.Key()] = resource
	a.ensureComposerFooterRefs(true)
	if len(a.jobs) != 0 {
		t.Fatal("published loading snapshot admitted a duplicate")
	}
	resource.State = contracts.LoadReady
	a.state.RepoRefs[a.footerGit.Scope.Key()] = resource
	a.ensureComposerFooterRefs(true)
	if len(a.jobs) != 1 {
		t.Fatal("completed refresh prevented the next explicit refresh")
	}
}

func TestComposerFooterDefaultPlansDoNotPinCachedBranch(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	scope := a.footerGit.Scope
	a.state.RepoRefs[scope.Key()] = contracts.RepoRefs{Scope: scope, State: contracts.LoadReady,
		Rows: []contracts.RepoRef{{Name: "obsolete-cached-branch", Current: true}}}
	if plan := a.composerFooterCheckoutPlan(); plan.Kind != contracts.CheckoutCurrent || plan.Branch != "" {
		t.Fatalf("default current checkout pinned an unverified cached branch: %+v", plan)
	}
	a.footerGit.Kind = contracts.CheckoutNew
	if plan := a.composerFooterCheckoutPlan(); plan.Base != "" {
		t.Fatalf("default new worktree pinned an unverified cached HEAD: %+v", plan)
	}
}

func TestComposerFooterRefreshKeepsExplicitWorktreeDestination(t *testing.T) {
	a := footerGitTestApp(t)
	a.pickComposerFooterRef(contracts.RepoRef{Name: "feature/parallel", WorktreePath: parallelTree(t, a).Path})
	scope := a.footerGit.Scope
	for _, status := range []contracts.LoadStatus{contracts.LoadLoading, contracts.LoadError} {
		t.Run(string(status), func(t *testing.T) {
			resource := a.state.RepoRefs[scope.Key()]
			resource.State = status
			a.state.RepoRefs[scope.Key()] = resource
			plan := a.composerFooterCheckoutPlan()
			if plan.Kind != contracts.CheckoutReuse || plan.Path != parallelTree(t, a).Path || plan.Branch != "feature/parallel" {
				t.Fatalf("refresh retargeted an explicit worktree selection: %+v", plan)
			}
		})
	}
}

func TestComposerFooterRefreshKeepsCurrentKeyboardRow(t *testing.T) {
	a := footerGitTestApp(t)
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	scope := a.footerGit.Scope
	resource := a.state.RepoRefs[scope.Key()]
	resource.Generation++
	resource.Rows = append([]contracts.RepoRef{{Name: "added-before-current"}}, resource.Rows...)
	applyFooterRefs(a, scope, resource)
	tt.Frame()
	rows := footerFilteredRefs(resource, "")
	if rows[a.footerGit.Cursor].Name != "main" {
		t.Fatalf("refresh moved keyboard choice to another branch: %+v", rows[a.footerGit.Cursor])
	}
	tt.Key(0, ui.KeyEnter)
	if a.footerGit.Branch != "main" || a.state.Projects[0].Branch != "main" {
		t.Fatal("Enter after refresh switched to an unchosen branch")
	}
}

func TestComposerFooterCachedRowsStayVisibleWhileRefreshIsQueuedLoadingOrFailed(t *testing.T) {
	a := footerGitTestApp(t)
	a.jobs = make(chan appJob, 128)
	defer func() { a.jobs = nil }()
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	if len(a.jobs) != 1 {
		t.Fatal("opening the picker did not immediately queue a refresh")
	}
	assertCachedRow := func() {
		t.Helper()
		if _, ok := tt.Find("Ref feature/search"); !ok {
			t.Fatal("refresh hid the previous successful ref list")
		}
	}
	assertCachedRow() // No host loading snapshot has arrived yet.
	scope := a.footerGit.Scope
	resource := a.state.RepoRefs[scope.Key()]
	resource.State, resource.Generation = contracts.LoadLoading, resource.Generation+1
	applyFooterRefs(a, scope, resource)
	tt.Frame()
	assertCachedRow()
	footerGitClick(t, a, tt, "Search refs")
	tt.Type("search")
	assertCachedRow()
	if _, ok := tt.Find("Ref main"); ok {
		t.Fatal("cached refs ignored the search query")
	}
	resource.State, resource.Error = contracts.LoadError, "Refresh fixture unavailable"
	applyFooterRefs(a, scope, resource)
	tt.Frame()
	assertCachedRow()
	if _, ok := tt.Find("Retry refs"); !ok || !tt.HasText(resource.Error) {
		t.Fatal("failed refresh hid the cache or lost its retry/error")
	}
	footerGitClick(t, a, tt, "Retry refs")
	assertCachedRow()
	if len(a.jobs) != 2 {
		t.Fatal("retry did not queue a new refresh")
	}
}

func TestComposerFooterRefreshPreservesNavigatedCursorByRefName(t *testing.T) {
	a := footerGitTestApp(t)
	a.jobs = make(chan appJob, 128)
	defer func() { a.jobs = nil }()
	a.footerGit.Kind = contracts.CheckoutNew
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	tt.Key(0, ui.KeyDown)
	scope := a.footerGit.Scope
	resource := a.state.RepoRefs[scope.Key()]
	chosen := footerFilteredRefs(resource, "")[a.footerGit.Cursor].Name
	if chosen == "main" {
		t.Fatal("fixture did not navigate away from the current ref")
	}
	resource.Generation++
	resource.Rows = append([]contracts.RepoRef{{Name: "inserted-before-the-cursor"}}, resource.Rows...)
	applyFooterRefs(a, scope, resource)
	tt.Frame()
	if got := footerFilteredRefs(resource, "")[a.footerGit.Cursor].Name; got != chosen {
		t.Fatalf("refresh shifted the cursor from %q to %q", chosen, got)
	}
	tt.Key(0, ui.KeyEnter)
	if a.footerGit.Branch != chosen {
		t.Fatal("Enter selected a different branch after refresh")
	}
}

func TestComposerFooterCachedSelectionWaitsForRefreshBeforeSwitching(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run(fmt.Sprint(removed), func(t *testing.T) {
			a := footerGitTestApp(t)
			a.jobs = make(chan appJob, 128)
			defer func() { a.jobs = nil }()
			tt := footerGitTester(a)
			footerGitClick(t, a, tt, "Select ref")
			footerGitClick(t, a, tt, "Ref feature/search")
			if a.footerGit.PendingRef != "feature/search" || len(a.jobs) != 1 {
				t.Fatal("cached selection raced the queued refresh")
			}
			a.draft = "Keep pending branch draft"
			if a.send(a.draft, "") || a.draft != "Keep pending branch draft" {
				t.Fatal("send ran on the old branch before pending selection completed")
			}
			scope := a.footerGit.Scope
			resource := a.state.RepoRefs[scope.Key()]
			resource.Generation++
			if removed {
				resource.Rows = []contracts.RepoRef{{Name: "main", Current: true}}
			}
			applyFooterRefs(a, scope, resource)
			tt.Frame()
			if a.footerGit.PendingRef != "" {
				t.Fatal("completed refresh retained a pending selection")
			}
			refresh := <-a.jobs
			if cmd, ok := refresh.Operation.(contracts.ChangeGitRef); !ok || cmd.Action != contracts.GitListRefs {
				t.Fatal("first operation was not the refresh")
			}
			if removed {
				if len(a.jobs) != 0 || a.footerGit.SwitchError == "" || a.footerGit.Branch != "" {
					t.Fatal("removed cached ref switched to a different branch or lost its error")
				}
				return
			}
			if len(a.jobs) != 1 {
				t.Fatal("completed refresh did not release the chosen branch switch")
			}
			switchCommand := <-a.jobs
			if cmd, ok := switchCommand.Operation.(contracts.ChangeGitRef); !ok || cmd.Action != contracts.GitSwitchRef || cmd.Ref != "feature/search" {
				t.Fatalf("wrong deferred operation: %+v", switchCommand)
			}
		})
	}
}

func TestComposerFooterFailedCheckoutRestoresDraftAndRefreshes(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	holdDesktopJobs(t, a)
	a.pendingNew = true
	a.pendingSends = map[string]primaryPendingSend{"": {RequestID: "stale-selection", DraftEpoch: a.draftEpoch}}
	command := contracts.SendMessage{ProjectID: a.projectID,
		RequestID: "stale-selection", Text: "Keep this draft", Attachments: []contracts.Attachment{{Name: "draft.txt"}},
		Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: "old"},
	}
	a.commandFinished(command, errors.New("selected checkout changed"))
	if a.pendingNew || a.draft != command.Text || len(a.attachments) != 1 {
		t.Fatal("failed checkout lost the pending message or left send locked")
	}
	if len(a.jobs) != 1 {
		t.Fatalf("jobs=%d", len(a.jobs))
	}
	if cmd, ok := (<-a.jobs).Operation.(contracts.ChangeGitRef); !ok || cmd.Action != contracts.GitListRefs || cmd.Scope != a.footerGit.Scope {
		t.Fatal("failed checkout did not refresh repository refs")
	}
}

func TestComposerFooterScopeAndGenerationRejectLateSwitch(t *testing.T) {
	a := footerGitTestApp(t)
	oldScope := a.footerGit.Scope
	a.jobs = make(chan appJob, 2)
	defer func() { a.jobs = nil }()
	a.dispatchRefChange(contracts.ChangeGitRef{Action: contracts.GitSwitchRef, Scope: oldScope, Ref: "topic"})
	late := <-a.jobs
	a.footerGit.Kind = contracts.CheckoutNew
	a.state.Projects = append(a.state.Projects, contracts.Project{ID: "other", Path: t.TempDir(), DeviceID: "local", GitDetected: true})
	a.projectID = "other"
	a.syncComposerFooterGit()
	if a.footerGit.HeldRef == nil || a.footerGit.HeldRef.Name != "main" {
		t.Fatal("project transition lost the held display ref")
	}
	if plan := a.composerFooterCheckoutPlan(); plan.Branch != "" || plan.Kind != contracts.CheckoutCurrent {
		t.Fatalf("display-only held ref escaped into new project plan: %+v", plan)
	}
	a.finishDispatchedCommand(late, errors.New("late old project failure"))
	if a.footerGit.SwitchError != "" {
		t.Fatal("old project command overwrote the current menu")
	}
	a.projectID = oldScope.ProjectID
	a.syncComposerFooterGit()
	if a.footerGit.Kind != contracts.CheckoutNew || a.footerGit.Branch != "" {
		t.Fatal("project checkout-kind memory retained the wrong branch")
	}
	f := &a.footerGit
	resource := a.state.RepoRefs[f.Scope.Key()]
	f.Switching, f.SwitchBaseline = "feature/search", resource.Generation
	a.syncComposerFooterGit()
	if f.Switching == "" {
		t.Fatal("old ready snapshot acknowledged a newer switch")
	}
	resource.Generation++
	resource.SwitchError = "dirty tree"
	a.state.RepoRefs[f.Scope.Key()] = resource
	a.syncComposerFooterGit()
	if f.Switching != "" || f.SwitchError != "dirty tree" || f.Branch != "" {
		t.Fatal("new generation did not preserve failed switch semantics")
	}
}

func TestComposerFooterHidesRefPickerWithoutGit(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	tt := footerGitTester(a)
	snapshot := a.state
	snapshot.Revision++
	snapshot.Projects = slices.Clone(snapshot.Projects)
	snapshot.Projects[0].GitDetected = false
	a.apply(snapshot)
	tt.Frame()
	if _, ok := tt.Find("Select ref"); ok {
		t.Fatal("non-Git project displayed a ref picker")
	}
}

func TestComposerFooterRefSearchFiltersBeforeSourceCap(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	resource := a.state.RepoRefs[a.footerGit.Scope.Key()]
	resource.Rows = nil
	for i := range 305 {
		resource.Rows = append(resource.Rows, contracts.RepoRef{Name: fmt.Sprintf("topic-%03d", i)})
	}
	a.state.RepoRefs[a.footerGit.Scope.Key()] = resource
	a.state.Projects[0].Branches = nil
	for _, row := range resource.Rows {
		a.state.Projects[0].Branches = append(a.state.Projects[0].Branches, row.Name)
	}
	holdDesktopJobs(t, a)
	a.syncComposerFooterGit()
	a.footerGit.Kind = contracts.CheckoutNew
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	if len(a.jobs) != 1 {
		t.Fatal("missing refresh")
	}
	job := <-a.jobs
	resource.Generation++
	applyFooterRefs(a, a.footerGit.Scope, resource)
	a.commandFinished(job.Operation, nil)
	tt.Frame()

	if !tt.HasText("Showing 300 of 305 refs") {
		t.Fatal("frozen source's 300-row disclosure missing")
	}
	footerGitClick(t, a, tt, "Search refs")
	tt.Type("304")
	if _, ok := tt.Find("Ref topic-304"); !ok || tt.HasText("Showing 300 of 305 refs") {
		t.Fatal("search did not reach a ref beyond the unfiltered cap")
	}
	tt.Key(0, ui.KeyEnter)
	if a.footerGit.Branch != "topic-304" || a.footerGit.RefOpen {
		t.Fatal("filtered keyboard selection lost the underlying ref ID")
	}
}

func TestComposerFooterRefRankingAndReopenKeepsSelectedKeyboardRow(t *testing.T) {
	a := gitProjectApp(t, initDesktopRepo(t))
	resource := a.state.RepoRefs[a.footerGit.Scope.Key()]
	resource.Rows = []contracts.RepoRef{{Name: "feature/topic"}, {Name: "topic-one"}, {Name: "TOPIC-two"}, {Name: "main", Current: true}}
	a.state.RepoRefs[a.footerGit.Scope.Key()] = resource
	a.state.Projects[0].Branches = []string{"feature/topic", "topic-one", "TOPIC-two", "main"}
	holdDesktopJobs(t, a)
	a.syncComposerFooterGit()
	rows := footerFilteredRefs(resource, " TOPIC ")
	if len(rows) != 3 || rows[0].Name != "topic-one" || rows[1].Name != "TOPIC-two" || rows[2].Name != "feature/topic" {
		t.Fatalf("source trimmed, stable prefix/substring ranking lost: %+v", rows)
	}
	a.footerGit.Kind, a.footerGit.Branch = contracts.CheckoutNew, "TOPIC-two"
	tt := footerGitTester(a)
	footerGitClick(t, a, tt, "Select ref")
	if len(a.jobs) != 1 {
		t.Fatal("missing refresh")
	}
	job := <-a.jobs
	resource.Generation++
	applyFooterRefs(a, a.footerGit.Scope, resource)
	a.commandFinished(job.Operation, nil)
	tt.Frame()

	if a.footerGit.Cursor != 2 {
		t.Fatal("reopening the ref menu highlighted a different branch")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.footerGit.RefOpen || a.footerGit.Branch != "TOPIC-two" {
		t.Fatal("modified Enter selected a different reopened ref")
	}
}

func TestComposerFooterRemovedWorktreeUpdatesAfterNewTask(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{420, 1320} {
			t.Run(fmt.Sprintf("dark=%v/width=%v", dark, width), func(t *testing.T) {
				a := footerGitTestApp(t)
				a.sessionID = a.state.Sessions[0].ID
				original := a.currentSession()
				original.CWD = "/removed/checkout"
				original.Branch = "topic/old"
				original.WorktreeID = "removed-tree"
				original.WorktreeMissing = true
				for i := range a.state.Sessions {
					if a.state.Sessions[i].ID == original.ID {
						a.state.Sessions[i] = original
					}
				}
				tt := ui.NewTester(func() {
					c := ui.Current()
					a.palette = design.Palette("gcode-dark", dark)
					c.SetTheme(a.palette.UI())
					ui.Row().Style(style.Width(style.Fill)).Children(func() { a.composerFooterGit() })
				}, float32(width), 200)
				tt.Frame()
				if !tt.HasText("Worktree removed") || !tt.HasText("topic/old") {
					t.Fatal("removed worktree lost its historical branch or marker")
				}
				snapshot := a.state
				snapshot.Revision++
				snapshot.Sessions = slices.Clone(snapshot.Sessions)
				for i := range snapshot.Sessions {
					if snapshot.Sessions[i].ID == original.ID {
						snapshot.Sessions[i].CWD = snapshot.Projects[0].Path
						snapshot.Sessions[i].Branch = "main"
						snapshot.Sessions[i].WorktreeID = ""
						snapshot.Sessions[i].WorktreeMissing = false
					}
				}
				a.apply(snapshot)
				tt.Frame()
				if tt.HasText("Worktree removed") || !tt.HasText("main") {
					t.Fatal("next task kept removed-worktree presentation")
				}
			})
		}
	}
}

func TestComposerReopeningRefsDuringInitialScanKeepsNewBranches(t *testing.T) {
	a := footerGitTestApp(t)
	a.jobs = make(chan appJob, 8)
	defer func() { a.jobs = nil }()
	tt := footerGitTester(a)
	scope := a.footerGit.Scope
	key := scope.Key()
	finishList := func() contracts.Snapshot {
		t.Helper()
		if len(a.jobs) != 1 {
			t.Fatalf("queued ref operations: %d", len(a.jobs))
		}
		cmd, ok := (<-a.jobs).Operation.(contracts.ChangeGitRef)
		if !ok || cmd.Action != contracts.GitListRefs {
			t.Fatalf("wanted a branch listing, got %+v", cmd)
		}
		if err := cmd.Apply(t.Context(), a.service); err != nil {
			t.Fatal(err)
		}
		return awaitDesktopSnapshot(t, a.service, "", func(s contracts.Snapshot) bool {
			return s.RepoRefs[key].State == contracts.LoadReady && s.RepoRefs[key].Generation > a.state.RepoRefs[key].Generation
		})
	}
	a.ensureComposerFooterRefs(true)
	previous := finishList()
	footerGitClick(t, a, tt, "New worktree")
	footerGitClick(t, a, tt, "New worktree")
	if a.footerGit.PendingRef != "" || a.footerGit.Branch != "" {
		t.Errorf("toggling the checkout pinned the old branch: pending=%q selected=%q", a.footerGit.PendingRef, a.footerGit.Branch)
	}
	if output, err := exec.CommandContext(t.Context(), "git", "-C", scope.RepoPath, "branch", "after-refresh").CombinedOutput(); err != nil {
		t.Fatalf("git branch: %s %v", output, err)
	}
	footerGitClick(t, a, tt, "Select ref")
	if len(a.jobs) != 0 {
		t.Fatal("overlapping Git requests")
	}
	a.apply(previous)
	tt.Frame()
	if !a.footerGit.RefOpen {
		t.Fatal("delayed result closed the branch menu")
	}
	a.apply(finishList())
	tt.Frame()
	if _, ok := tt.Find("Ref after-refresh"); !ok {
		t.Fatalf("new branch was not loaded: %v", tt.Texts())
	}
}

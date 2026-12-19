package engine

// 本文件是“每个 publishLocked 调用点显式声明域”的门禁（docs/roadmap-remote-v2.md §3.5）：
//   - 站点清单：扫描源码里的每一处 publishLocked / publishWithEntryOpsLocked，断言它的
//     kind 已经在 patch.go 登记（补丁域表或带原因的兜底表），并且仍然发整份快照的站点
//     只出现在白名单文件里、数量与登记值一致。patch_test.go 已有的断言（kind 至少被
//     描述一次、两张表不重叠）在这里不重复，这里补的是“按站点”的门禁。
//   - 实跑：直接触发站点自己的代码路径（不是手动 publish），断言到达订阅者的帧
//     带 Patch、不带 Snapshot，且补丁点名的域就是该站点登记的那一组。
//   - 字节：12 会话夹具下的实测读数，是 R1（单帧 ≤ 2 KiB）的现状账。只改事件会话
//     那一行/那几条正文/文件树那几条条目/几个设置字段的站点已经条目化（patch.go 的
//     patchEntryOpKinds 与站点自证的 patchEntryDelta）并进 2 KiB；仍然整段的站点
//     （automation.due 的定义表与运行历史、settings 词表外的字段、session.reorder 的
//     组序重写）在 patchSiteBudget 与对应的专项用例里写明为什么 ops 表达不了它、
//     以及剩余缺口。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

// patchSite 是源码里的一处 publishLocked 调用点。
type patchSite struct {
	File string
	Line int
	Kind string
}

// patchSitePattern 与 patch_test.go 的 sourcePublishedKinds 取同一个形状：
// 只认字面量 kind；变量转发的站点由 publishedKinds/forwardedPublishedKinds 覆盖。
// 站点自证的增量走 publishWithEntryOpsLocked，同样是一门 publishLocked，一起扫。
var patchSitePattern = regexp.MustCompile(`(?:publishLocked|publishWithEntryOpsLocked|tx\.commit)\(contracts\.Event\{[^)]*?Kind:\s*"([^"]+)"`)

// scanPatchSites 列出 internal/engine 非测试源码里的全部发布点。
func scanPatchSites(t *testing.T) []patchSite {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var sites []patchSite
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(path.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range patchSitePattern.FindAllStringSubmatchIndex(string(source), -1) {
			sites = append(sites, patchSite{
				File: name,
				Line: strings.Count(string(source[:match[0]]), "\n") + 1,
				Kind: string(source[match[2]:match[3]]),
			})
		}
	}
	return sites
}

// residualSites 登记仍然整份快照的站点：kind → 文件 → 该文件里的站点数。
// 出现未登记的文件，或某个文件的站点数变了，门禁失败——新增的兜底站点必须
// 自己说明为什么写不出域，不能沿用上一个站点的理由。
var residualSites = map[string]map[string]int{
	"state.changed": {"mutations_configuration.go": 4, "mutations_conversation.go": 3, "mutations_messages.go": 1, "mutations_workspace.go": 5},
	// 技能/命令/MCP 配置与测试状态：UserResources 没有补丁域。
	"user.resources.changed": {"mutations_configuration.go": 1, "user_resources.go": 3},
	// storage.change 改 Runtime。
	"storage.changed": {"mutations_configuration.go": 1},
	// Git 引用刷新：RepoRefs + Projects。
	"git.refs.changed": {"worktree.go": 2, "worktree_management.go": 2, "auto_archive_delete.go": 1},
	// 供应商模型检查与抓取进度：customProviders。
	"providers.changed": {"provider_checks.go": 4},
}

// TestPatchSitesNameRegisteredDomains 是站点级门禁：每一处 publishLocked 的 kind
// 都必须能查到域集合；写不出域的站点只能出现在 residualSites 登记的位置。
func TestPatchSitesNameRegisteredDomains(t *testing.T) {
	sites := scanPatchSites(t)
	if len(sites) < 90 {
		t.Fatalf("source scan found only %d publish sites; the scan stopped matching", len(sites))
	}
	counted := map[string]map[string]int{}
	for _, site := range sites {
		reason, snapshotOnly := patchSnapshotOnly[site.Kind]
		if !snapshotOnly {
			if patchDomains(site.Kind) == nil {
				t.Fatalf("%s:%d publishes %q, which names no domain and no snapshot-only reason", site.File, site.Line, site.Kind)
			}
			continue
		}
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("%s:%d publishes %q without a snapshot-only reason", site.File, site.Line, site.Kind)
		}
		allowed, registered := residualSites[site.Kind]
		if !registered {
			t.Fatalf("%s:%d publishes %q, which still ships whole snapshots but is not in residualSites", site.File, site.Line, site.Kind)
		}
		if _, ok := allowed[site.File]; !ok {
			t.Fatalf("%s:%d ships a whole snapshot for %q from an unregistered file", site.File, site.Line, site.Kind)
		}
		if counted[site.Kind] == nil {
			counted[site.Kind] = map[string]int{}
		}
		counted[site.Kind][site.File]++
	}
	for kind, files := range residualSites {
		for file, want := range files {
			if counted[kind][file] != want {
				t.Fatalf("%q has %d whole-snapshot sites in %s, registered %d: update patch.go and residualSites together",
					kind, counted[kind][file], file, want)
			}
		}
	}
	byKind := map[string]int{}
	for _, site := range sites {
		byKind[site.Kind]++
	}
	t.Logf("%d publish sites across %d kinds; whole-snapshot kinds: %v", len(sites), len(byKind), keys(patchSnapshotOnly))
	for _, kind := range []string{"state.changed", "user.resources.changed", "automation.due", "automation.definitions.changed", "catalog.changed", "terminal.resized", "session.created", "settings.changed"} {
		if byKind[kind] > 0 {
			t.Logf("  %-32s %d site(s)", kind, byKind[kind])
		}
	}
}

// patchSitesFixture 是 R1 的字节夹具：一个项目、12 个会话、一条手工自动化。
func patchSitesFixture(t *testing.T) *Engine {
	t.Helper()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	job := contracts.Automation{
		Name: "Scheduled review", Prompt: "Reply with Done", ModelID: "goal/model",
		ProjectID: state.Projects[0].ID, Mode: "manual", Enabled: true,
	}
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &job}); err != nil {
		t.Fatal(err)
	}
	return core
}

// patchSiteFrame 触发一个站点，返回它发布的那一帧、这一帧的字节数与整份快照的
// 字节数（用来证明“补丁远小于整份投影”）。
func patchSiteFrame(t *testing.T, core *Engine, wantKind string, trigger func()) (wire.Frame, int, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	whole := 0
	if initial := events.next(t); initial.Snapshot != nil {
		encoded, err := json.Marshal(*initial.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		whole = len(encoded)
	}
	trigger()
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Kind != wantKind {
				continue
			}
			if event.Snapshot != nil {
				encoded, err := json.Marshal(*event.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				t.Fatalf("%s still published a whole snapshot (%d B): register its domains in patch.go", wantKind, len(encoded))
			}
			if event.Patch == nil {
				t.Fatalf("%s published neither a delta nor a snapshot", wantKind)
			}
			encoded, err := event.Patch.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			return event, encoded, whole
		case <-ctx.Done():
			t.Fatalf("%s never reached the subscriber: %v", wantKind, ctx.Err())
		}
	}
}

// expectDomains 断言补丁点名的域集合与站点登记的完全一致：少一个域客户端会永久
// 停在旧值上，多一个域则是把整段字节白白发出去。
//
// 条目级 ops 作用在同一个域上：一个只发 ops 的帧同样“点名”了那个域，所以集合由
// Domains 与 Ops 合并得出（`session.created` 就是只带一条 sessions upsert 的帧）。
func expectDomains(t *testing.T, event wire.Frame, want []contracts.PatchDomain) {
	t.Helper()
	got := patchFrameDomains(event.Patch)
	expected := make([]string, 0, len(want))
	for _, domain := range want {
		expected = append(expected, string(domain))
	}
	slices.Sort(got)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Fatalf("%s named domains %v, registered %v", event.Kind, got, expected)
	}
}

// patchFrameDomains 是一个帧名点到的域集合：整域替换与条目级 ops 都算。
func patchFrameDomains(patch *contracts.PatchSet) []string {
	seen := map[contracts.PatchDomain]bool{}
	var domains []string
	add := func(domain contracts.PatchDomain) {
		if seen[domain] {
			return
		}
		seen[domain] = true
		domains = append(domains, string(domain))
	}
	for _, domain := range patch.Domains {
		add(domain.Domain)
	}
	for _, op := range patch.Ops {
		add(op.Domain)
	}
	return domains
}

// TestPatchSiteSequenceRebuildsTheSectionsItNames 是域集合的完整性证明：每执行
// 一条命令，订阅者只应用这一轮发布的补丁，然后与宿主自己的投影逐区段比对。
// 少写一个域会在这里立刻暴露成一处永久的旧值。
func TestPatchSiteSequenceRebuildsTheSectionsItNames(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pinned := true
	steps := []contracts.Operation{
		contracts.CreateSession{ProjectID: base.Projects[0].ID},
		contracts.UpdateSession{Session: &contracts.SessionUpdate{ID: base.Sessions[0].ID, Pinned: &pinned}},
		contracts.CreateGroup{Text: "Review"},
		contracts.UpdateSettings{Settings: &base.Settings},
		contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &contracts.Automation{
			Name: "Second review", Prompt: "Reply with Done", ModelID: "goal/model",
			ProjectID: base.Projects[0].ID, Mode: "manual", Enabled: true,
		}},
	}
	for _, command := range steps {
		if err := command.Apply(ctx, core); err != nil {
			t.Fatalf("%T: %v", command, err)
		}
		assertPatchSiteSections(t, core, ctx, events, &view, fmt.Sprintf("%T", command))
	}
	grouped, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []contracts.Operation{
		contracts.DeleteGroup{ID: grouped.SessionGroups[0].ID},
		contracts.DeleteSession{ID: base.Sessions[0].ID},
		contracts.EditAutomation{Action: contracts.DeleteAutomation, ID: base.Automations[0].ID},
	} {
		if err := command.Apply(ctx, core); err != nil {
			t.Fatalf("%T: %v", command, err)
		}
		assertPatchSiteSections(t, core, ctx, events, &view, fmt.Sprintf("%T", command))
	}
}

// assertPatchSiteSections 排空这一轮发布的所有帧，应用后逐区段比对宿主。
func assertPatchSiteSections(t *testing.T, core *Engine, ctx context.Context, events *frameStream, view *contracts.Snapshot, step string) {
	t.Helper()
	applied := 0
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Snapshot != nil:
				*view = *event.Snapshot
			case event.Patch != nil:
				if _, err := contracts.ApplyPatch(view, *event.Patch); err != nil {
					t.Fatalf("%s: apply %s patch: %v", step, event.Kind, err)
				}
				applied++
			}
			continue
		default:
		}
		break
	}
	if applied == 0 {
		t.Fatalf("%s published no typed delta, so the subscriber's view could only drift", step)
	}
	authoritative, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := json.Marshal(patchSiteNamedSections(*view))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(patchSiteNamedSections(authoritative))
	if err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != string(expected) {
		t.Fatalf("%s: replayed deltas diverge from the host\nrebuilt=%s\nhost=%s", step, firstDifference(string(rebuilt), string(expected)), firstDifference(string(expected), string(rebuilt)))
	}
}

// firstDifference 截出第一处不同的窗口，避免整份投影把日志淹掉。
func firstDifference(left, right string) string {
	const window = 240
	index := 0
	for index < len(left) && index < len(right) && left[index] == right[index] {
		index++
	}
	start := index - window/3
	if start < 0 {
		start = 0
	}
	end := min(len(left), index+window)
	return fmt.Sprintf("byte %d: …%s…", index, left[start:end])
}

// patchSiteNamedSections 只包含本轮搬进补丁词汇表的区段：词汇表未覆盖的区段
// （Projects、CustomProviders 等）本来就随整份帧刷新。
type patchSiteNamedSections contracts.Snapshot

func (sections patchSiteNamedSections) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Sessions       []contracts.Session
		SessionGroups  []contracts.SessionGroup
		Messages       map[string][]contracts.Message
		Runs           []contracts.Run
		Queue          []contracts.QueuedMessage
		Automations    []contracts.Automation
		AutomationRuns []contracts.AutomationRun
		Settings       contracts.Settings
		ModelCatalog   contracts.ModelCatalogState
	}{sections.Sessions, sections.SessionGroups, sections.Messages, sections.Runs,
		sections.Queue, sections.Automations, sections.AutomationRuns, sections.Settings, sections.ModelCatalog})
}

// patchSiteBudget 是各站点在 12 会话夹具下的字节上限。
//
// 条目级 ops（patch.go 的 patchEntryOpKinds 与站点自证的 patchEntryDelta）把
// “只改一行会话/几条正文/文件树的几条条目/几个设置字段”的站点拉进了 R1：sessions
// 整段在 12 会话夹具下就有 ~7 KB，settings 整段 ~4 KB，条目化之后这些站点按 2 KiB
// 断言。仍然超出 2 KiB 的站点是 ops 表达不了的形态，上限按实测留一档余量，同时必须
// 远小于整份投影（~30 KB）——退回整份快照会立刻超标，这是这些上限要防的回归：
//   - automation.due：一次触发涉及会话行 + 正文 + run + 定义表 + 运行历史（后三段在
//     夹具里各只有一行，条目化只会更贵），12 会话夹具下实测见日志。
//
// session.created 已经条目化：宿主把新会话插在列表首位，帧里是一条 sessions upsert
// 带 position:"head"（见 patch.go 的 patchEntryOpKinds），所以按 R1 断言。
//
// settings.changed 按 R1 断言的是**词表内**的变化（appearance.mode/themeId/fontSize/
// codeFontSize/reduceMotion/pauseInBackground → 一条 patchSettings op，实测 177 B）。
// 词表之外的字段（ShowIcons、sidebarWidth、general.* 等）仍然整段发（实测 4125 B），
// 那条回退由 TestPatchSettingsFallsBackOutsideTheFieldVocabulary 记录，不在这里放宽。
var patchSiteBudget = map[string]int{
	"automation.due":                 4 << 10,
	"automation.definitions.changed": 2 << 10,
	"catalog.changed":                2 << 10,
	// 文件树：变化的条目按 upsert/remove 发，首扫一棵新树时才退回整段（那一段等于
	// 树本身的大小，与这里的两文件夹具无关）。
	"project.files.changed": 2048,
	"session.created":       2048,
	"session.edited":        2048,
	"settings.changed":      2048,
	"terminal.resized":      2 << 10,
}

// checkPatchSiteBudget 断言一帧补丁在上限之内，并把实测读数写进日志。
func checkPatchSiteBudget(t *testing.T, kind string, bytes, whole int) {
	t.Helper()
	limit, ok := patchSiteBudget[kind]
	if !ok {
		t.Fatalf("%s has no byte budget: measure it and register one", kind)
	}
	t.Logf("%s: %d B patch (limit %d B), whole snapshot %d B", kind, bytes, limit, whole)
	if bytes > limit {
		t.Fatalf("%s patch is %d B, over its %d B budget", kind, bytes, limit)
	}
	if bytes >= whole {
		t.Fatalf("%s patch (%d B) is not smaller than the whole snapshot (%d B)", kind, bytes, whole)
	}
}

// TestPatchSiteFramesNameOnlyTheirDomains 逐个触发站点，断言帧形状与域集合。
func TestPatchSiteFramesNameOnlyTheirDomains(t *testing.T) {
	t.Run("automation trigger", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		event, bytes, whole := patchSiteFrame(t, core, "automation.due", func() {
			if err := core.RunAutomation(t.Context(), contracts.RunAutomation{ID: state.Automations[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, patchDomains("automation.due"))
		checkPatchSiteBudget(t, "automation.due", bytes, whole)
	})

	t.Run("automation definitions", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		job := state.Automations[0]
		job.Name = "Renamed review"
		event, bytes, whole := patchSiteFrame(t, core, "automation.definitions.changed", func() {
			if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &job}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, patchDomains("automation.definitions.changed"))
		checkPatchSiteBudget(t, "automation.definitions.changed", bytes, whole)
	})

	t.Run("model catalog", func(t *testing.T) {
		upstream := newModelCatalogServer(t)
		core := modelCatalogFixture(t, upstream)
		for range 12 {
			if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
				t.Fatal(err)
			}
		}
		upstream.arm()
		waitForModelCatalogState(t, core, contracts.CatalogReady)
		// The settled edge is published by the watcher as soon as the refresh
		// lands; the retry reports loading first and settles again.
		if err := core.RefreshModelCatalog(t.Context(), contracts.RefreshModelCatalog{}); err != nil {
			t.Fatal(err)
		}
		event, bytes, whole := patchSiteFrame(t, core, "catalog.changed", func() {
			upstream.arm()
		})
		expectDomains(t, event, patchDomains("catalog.changed"))
		checkPatchSiteBudget(t, "catalog.changed", bytes, whole)
	})

	t.Run("project file tree", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		// 先往工作区里放两个文件：这一帧的增量是“两条新条目”，否则一次没有变化的
		// 重扫什么都不发（那是对的行为，见 patch_ops_test.go 的文件树用例）。
		for _, name := range []string{"first.go", "second.go"} {
			if err := os.WriteFile(filepath.Join(state.Projects[0].Path, name), []byte("package fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		event, bytes, whole := patchSiteFrame(t, core, "project.files.changed", func() {
			if err := core.RefreshProjectFiles(t.Context(), contracts.RefreshProjectFiles{ID: state.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		// This fixture has no Git repository or repo-ref scope, so only the
		// changed project row and file tree are named in the actual frame.
		expectDomains(t, event, []contracts.PatchDomain{contracts.DomainProjects, contracts.DomainFiles})
		checkPatchSiteBudget(t, "project.files.changed", bytes, whole)
	})

	t.Run("session created by the command tail", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		event, bytes, whole := patchSiteFrame(t, core, "session.created", func() {
			if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, patchDomains("session.created"))
		checkPatchSiteBudget(t, "session.created", bytes, whole)
	})

	t.Run("session edited by the command tail", func(t *testing.T) {
		// session.update 走 session.edited 的单行分支：一条 sessions upsert（保位），
		// Queue 区段仍整段（归档会连带清排队行，这里两种分支共用同一帧）。
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		pinned := true
		event, bytes, whole := patchSiteFrame(t, core, "session.edited", func() {
			if err := core.UpdateSession(t.Context(), contracts.UpdateSession{
				Session: &contracts.SessionUpdate{ID: state.Sessions[0].ID, Pinned: &pinned}}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, patchDomains("session.edited"))
		checkPatchSiteBudget(t, "session.edited", bytes, whole)
	})

	t.Run("settings update", func(t *testing.T) {
		// 词表内的字段（appearance.*）：帧里是一条 patchSettings op，按 R1 断言。
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		settings := state.Settings
		settings.Appearance.FontSize = state.Settings.Appearance.FontSize + 1
		event, bytes, whole := patchSiteFrame(t, core, "settings.changed", func() {
			if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, patchDomains("settings.changed"))
		checkPatchSiteBudget(t, "settings.changed", bytes, whole)
		if slices.ContainsFunc(event.Patch.Domains, func(domain contracts.DomainPatch) bool {
			return domain.Domain == contracts.DomainSettings
		}) {
			t.Fatalf("a field-level change still shipped the whole settings section: %+v", event.Patch.Domains)
		}
	})
}

// TestPatchTerminalResizeSitePublishesTerminalsOnly 触发真实的终端 resize 站点。
// 单独成测试，因为它需要一条真实的 shell 会话。
func TestPatchTerminalResizeSitePublishesTerminalsOnly(t *testing.T) {
	core := patchSitesFixture(t)
	state, _ := core.Snapshot(t.Context())
	if err := core.CreateTerminal(t.Context(), contracts.CreateTerminal{ProjectID: state.Projects[0].ID}); err != nil {
		t.Skipf("no PTY available for the resize site: %v", err)
	}
	state, _ = core.Snapshot(t.Context())
	if len(state.Terminals) == 0 {
		t.Fatal("the terminal was created without a metadata row")
	}
	id := state.Terminals[len(state.Terminals)-1].ID
	t.Cleanup(func() {
		if err := core.CloseTerminal(context.Background(), contracts.CloseTerminal{ID: id}); err != nil {
			t.Logf("close terminal: %v", err)
		}
	})
	event, bytes, whole := patchSiteFrame(t, core, "terminal.resized", func() {
		// persist=true 是桌面与远程走的那条路（UpdateTerminal → terminalCommand），
		// 历史上它发的是 state.changed 整份快照。
		if err := core.UpdateTerminal(t.Context(), contracts.UpdateTerminal{
			Action: contracts.TerminalResize, ID: id, TerminalSize: &contracts.TerminalSize{Columns: 132, Rows: 43},
		}); err != nil {
			t.Fatal(err)
		}
	})
	expectDomains(t, event, patchDomains("terminal.resized"))
	checkPatchSiteBudget(t, "terminal.resized", bytes, whole)
}

// TestPatchResidualSitesStillShipTheDocumentedSnapshot 覆盖写不出域的站点：用户资源
// 站点仍然发整份快照（UserResources 没有补丁域），残留的命令派发尾部同理。这里
// 断言的是“登记的兜底仍然成立且原因还在”，不是“已经省下字节”。
func TestPatchResidualSitesStillShipTheDocumentedSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  string
		drive func(t *testing.T, core *Engine)
	}{
		{
			name: "user resources",
			kind: "user.resources.changed",
			drive: func(t *testing.T, core *Engine) {
				if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "command tail without a domain",
			kind: "state.changed",
			drive: func(t *testing.T, core *Engine) {
				if err := core.CreateProject(t.Context(), contracts.CreateProject{
					ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Second"},
				}); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := patchSitesFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			events, err := subscribeFrames(t, core, ctx)
			if err != nil {
				t.Fatal(err)
			}
			events.next(t)
			tc.drive(t, core)
			for {
				select {
				case raw := <-events.stream:
					event := events.encode(t, raw)
					if event.Kind != tc.kind {
						continue
					}
					if event.Snapshot == nil {
						t.Fatalf("%s published a delta (%+v); a site without a patch domain must ship the whole projection", tc.kind, event.Patch)
					}
					if patchDomains(tc.kind) != nil {
						t.Fatalf("%s now names domains; move it out of patchSnapshotOnly and into the site tests", tc.kind)
					}
					reason, registered := patchSnapshotOnly[tc.kind]
					if !registered || strings.TrimSpace(reason) == "" {
						t.Fatalf("%s ships a whole snapshot without a registered reason", tc.kind)
					}
					encoded, err := json.Marshal(*event.Snapshot)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("%s: whole snapshot %d B (reason: %s)", tc.kind, len(encoded), reason)
					return
				case <-ctx.Done():
					t.Fatalf("%s never reached the subscriber: %v", tc.kind, ctx.Err())
				}
			}
		})
	}
}

// TestPatchResidualSiteByteCeiling 记录兜底站点的字节代价：这些站点仍然发整份
// 快照，读数落在这里，RM5 逐域水合后由上面的站点测试接管。
func TestPatchResidualSiteByteCeiling(t *testing.T) {
	core := patchSitesFixture(t)
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sessions) < 12 {
		t.Fatalf("fixture has %d sessions, want 12", len(snapshot.Sessions))
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("12 sessions: one whole projection is %d B; the whole-snapshot kinds are %v",
		len(encoded), keys(patchSnapshotOnly))
}

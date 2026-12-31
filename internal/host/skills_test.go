package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/model"
	"gcode/internal/resources"
)

func TestSkillToolLoadsSelectedBodyOrForks(t *testing.T) {
	for _, fork := range []bool{false, true} {
		t.Run(fmt.Sprint(fork), func(t *testing.T) {
			var calls, children atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data := subagentRequest(t, r)
				text := fmt.Sprint(data["messages"])
				if calls.Add(1) == 1 {
					if !strings.Contains(text, "<name>verify</name>") || strings.Contains(text, "PRIVATE_BODY") {
						t.Error("missing summary or eager skill")
					}
					subagentWireCall(w, model.Chat, "skill", `{"skill":"verify","args":"test args"}`)
					return
				}
				if strings.Contains(text, "PRIVATE_BODY test args") {
					if fork {
						children.Add(1)
					}
					subagentText(w, model.Chat, "VERIFIED")
					return
				}
				if !fork || !strings.Contains(text, "VERIFIED") {
					t.Errorf("missing result: %.500s", text)
				}
				subagentText(w, model.Chat, "done")
			}))
			defer provider.Close()
			core, cwd := subagentCore(t, provider.URL, provider.URL, model.Chat)
			extra := ""
			if fork {
				extra = "context: fork\nagent: general-purpose\n"
			}
			writeAgentFile(t, cwd, ".gcode/skills/verify/SKILL.md", "---\nname: verify\ndescription: Verify\n"+extra+"---\nPRIVATE_BODY $ARGUMENTS")
			startSubagentParent(t, core)
			waitSubagentState(t, core, runsFinished)
			if fork && (calls.Load() != 3 || children.Load() != 1) || !fork && calls.Load() != 2 {
				t.Fatalf("calls=%d child=%d", calls.Load(), children.Load())
			}
		})
	}
}

func skillChanges(state *turnSkills, req *model.Request) model.Listings {
	state.update(req)
	req.Tools = []model.Tool{{Name: "skill"}}
	return listingDelta(req.History, pinnedListings(state.pinned), currentListings(req, state.lines, nil, nil), nil)
}

func TestSkillIncrementalDiscoveryAndProjectLimits(t *testing.T) {
	root := t.TempDir()
	writeAgentFile(t, root, ".gcode/skills.json", `{"allow":["pin","plain","manual","inner"]}`)
	for name, meta := range map[string]string{"pin": "always-inject: true", "plain": "", "manual": "disable-model-invocation: true", "hidden": "always-inject: true", "inner": ""} {
		dir := ".gcode/skills/"
		if name == "inner" {
			dir = "src/.agents/skills/"
		}
		writeAgentFile(t, root, dir+name+"/SKILL.md", "---\nname: "+name+"\ndescription: Check "+name+"\n"+meta+"\n---\nBODY_"+name)
	}
	c := resources.Load(resources.Paths{CWD: root})
	state := newTurnSkills(&c, root, 8000)
	initialList := skillChanges(state, &model.Request{})
	delta := initialList.Text()
	pin := state.pinned
	if !strings.Contains(pin, "Check pin") || strings.Contains(delta, "Check pin") || !strings.Contains(delta, "Check plain") || strings.Contains(pin+delta, "manual") || strings.Contains(pin+delta, "hidden") || strings.Contains(delta, "inner") {
		t.Fatalf("pin %q delta %q", pin, delta)
	}
	initial := model.Message{Role: "user", UserInput: true, Text: "check", Listings: initialList}
	history := []model.Message{initial, {Role: "assistant", Calls: []model.Call{{ID: "r", Name: "read", Arguments: `{"path":"src/file.go"}`}}}, {Role: "tool", CallID: "r", IsError: true}}
	if d := skillChanges(state, &model.Request{History: history}).Text(); d != "" {
		t.Fatal(d)
	}
	history = append(history, history[1], model.Message{Role: "tool", CallID: "r"})
	d := skillChanges(state, &model.Request{History: history}).Text()
	if !strings.Contains(d, "Check inner") || strings.Contains(d, "Check plain") {
		t.Fatal(d)
	}
	tool := (&turn{}).skillTool(state, nil)
	for _, name := range []string{"hidden", "manual", "../pin"} {
		if _, err := tool.Execute(t.Context(), root, json.RawMessage(fmt.Sprintf(`{"skill":%q}`, name))); err == nil {
			t.Fatalf("loaded %s", name)
		}
	}
	if _, err := c.Expand("/skill:hidden"); err == nil {
		t.Fatal("manual bypassed project limit")
	}
	if body, err := c.Expand("/skill:manual"); err != nil || !strings.Contains(body, "BODY_manual") {
		t.Fatal(body, err)
	}
	out, err := tool.Execute(t.Context(), root, json.RawMessage(`{"skill":"inner"}`))
	if err != nil || !strings.Contains(out.Text, "BODY_inner") {
		t.Fatal(out, err)
	}
	if delta := skillChanges(state, &model.Request{ContextChange: "compacted", History: []model.Message{{Summary: true, ReadFiles: []string{"src/file.go"}}}}).Text(); !strings.Contains(delta, "Check inner") || !strings.Contains(delta, "Check plain") {
		t.Fatal(delta)
	}
}

func TestSkillSummaryBudgetAndQuery(t *testing.T) {
	c := resources.Catalog{}
	for i := range 150 {
		c.Skills = append(c.Skills, resources.Markdown{Name: fmt.Sprintf("item%03d", i), Description: strings.Repeat("长", 500)})
	}
	c.Skills = append(c.Skills, resources.Markdown{Name: "zzz", Description: "pinned", Always: true})
	state := newTurnSkills(&c, "", 32000)
	list := skillChanges(state, &model.Request{}).Text()
	pin := state.pinned
	if !strings.Contains(pin, "zzz") || strings.Contains(list, "item149") || len(pin)+len(list) > 1650 || !strings.Contains(list, "item000") {
		t.Fatal("budget or priority")
	}
	out, err := (&turn{}).skillTool(newTurnSkills(&c, "", 32000), nil).Execute(t.Context(), "", json.RawMessage(`{"query":"item149"}`))
	if err != nil || !strings.Contains(out.Text, "item149") {
		t.Fatal(out, err)
	}
}

func TestSkillListingFollowsLiveCatalogWithoutChangingMessageIndices(t *testing.T) {
	c := resources.Catalog{Skills: []resources.Markdown{{Name: "two", Description: "still available"}}}
	original := []model.Message{{Role: "user", Text: "original", UserInput: true, Listings: model.Listings{skillEntry("<name>one</name> revoked"), skillEntry("<name>two</name> still available")}}, {Role: "assistant", Calls: []model.Call{{Name: "read", ID: "r"}}}, {Role: "tool", CallID: "r", Text: "data"}}
	req := model.Request{History: original}
	state := newTurnSkills(&c, "", 0)
	delta := skillChanges(state, &req)
	if len(delta) != 1 || delta[0].Name != "one" || delta[0].Line != "" {
		t.Fatal(delta)
	}
	history := withListings(req.History, append(delta, skillEntry("<name>three</name> new")))
	wire := listingMessages(history)
	if !strings.Contains(wire[4].Text, "Removed: one") || !strings.Contains(wire[0].Text, "revoked") {
		t.Fatal("changed original prefix or lost revocation")
	}
	if len(history) != 3 || len(wire) != 5 || wire[1].Text != "original" || wire[2].Calls[0].ID != wire[3].CallID || !strings.Contains(wire[4].Text, "three") || !strings.Contains(wire[0].Text, "two") {
		t.Fatalf("unexpected listing order: %+v", wire)
	}
}

func TestSkillProjectDenyAndManualFork(t *testing.T) {
	root := t.TempDir()
	writeAgentFile(t, root, ".gcode/skills/scan/SKILL.md", "---\nname: scan\ndescription: inspect\ndisable-model-invocation: true\ncontext: fork\n---\nFORK_PRIVATE")
	c := resources.Load(resources.Paths{CWD: root})
	state := newTurnSkills(&c, root, 0)
	state.fork = true
	tool := (&turn{}).skillTool(state, nil)
	if msg, err := c.Expand("/skill:scan item"); err != nil || strings.Contains(msg, "FORK_PRIVATE") || !strings.Contains(msg, "skill tool") {
		t.Fatalf("%s %v", msg, err)
	}
	for _, input := range []string{"do it", "/skill:scan item", "a different request"} {
		skillChanges(state, &model.Request{ContextChange: "compacted", History: []model.Message{{Role: "user", UserInput: true, SourceText: input}}})
		out, err := tool.Execute(t.Context(), root, json.RawMessage(`{"skill":"scan"}`))
		if err == nil || strings.Contains(out.Text, "FORK_PRIVATE") || strings.Contains(err.Error(), "requires explicit") != (input != "/skill:scan item") {
			t.Fatalf("%q: %+v %v", input, out, err)
		}
	}
	for _, contents := range []string{`{"allow":[]}`, `{"allow":null}`, `{"allow":"scan"}`, `{`} {
		writeAgentFile(t, root, ".gcode/skills.json", contents)
		c = resources.Load(resources.Paths{CWD: root})
		if len(c.Skills) != 0 || (len(c.Warnings) == 0) != (contents == `{"allow":[]}`) {
			t.Fatalf("not closed on invalid policy %+v", c)
		}
	}
}

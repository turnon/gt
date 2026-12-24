package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

func mockSessionAgent(g *pi.Agent) {
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{}}), nil)
		case "get_state":
			path, _ := fields["sessionPath"].(string)
			done(okResponse(cmdType, map[string]any{"sessionPath": path}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}
}

func TestConversationTagsOwnSeparateAgents(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)

	one := pi.SessionInfo{Path: "/tmp/one.jsonl", ID: "s1", FirstMessage: "First", Modified: time.Now(), Messages: 2}
	two := pi.SessionInfo{Path: "/tmp/two.jsonl", ID: "s2", FirstMessage: "Second", Modified: time.Now(), Messages: 3}

	// The initial empty new-session tag takes the first opened session.
	c.OpenSession(one)
	if got := c.CurrentAgent(); got != first {
		t.Fatalf("opening the first session replaced the pane's first agent")
	}

	// A second saved session gets its own tag and pi agent.
	c.OpenSession(two)
	second := c.CurrentAgent()
	if second == first {
		t.Fatal("two session tags share one pi agent")
	}
	if got := len(c.order); got != 2 {
		t.Fatalf("tags = %d, want 2", got)
	}
	if a.agents[paneKey{Tab: 0, Cell: "conversation"}] != second {
		t.Fatal("the pane's active agent did not follow the active tag")
	}

	// Activating the first tag switches back to its own agent.
	c.ActivateSessionTag(c.order[0].key)
	if got := c.CurrentAgent(); got != first {
		t.Fatal("activating a tag did not switch to its own agent")
	}
	if a.primaryAgent() != first {
		t.Fatal("the primary agent did not follow the active tag")
	}

	// Closing a tag stops its pi process.
	c.CloseSessionTag(c.order[1].key)
	if !second.Closing {
		t.Error("closing a tag did not shut down its pi agent")
	}
	if len(c.order) != 1 || c.order[0].agent != first {
		t.Fatalf("tags after closing = %d, active %v", len(c.order), c.CurrentAgent() == first)
	}
}

func TestConversationNewSessionAddsTagWithNewAgent(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)
	old := pi.SessionInfo{Path: "/tmp/old.jsonl", ID: "old", FirstMessage: "Old", Modified: time.Now(), Messages: 1}
	c.OpenSession(old)
	if len(c.order) != 1 || c.order[0].createdAsNew {
		t.Fatalf("opening a saved session did not bind the first tag: %+v", c.order)
	}

	c.NewSession()
	if len(c.order) != 2 {
		t.Fatalf("tags after New session = %d, want 2", len(c.order))
	}
	fresh := c.CurrentAgent()
	if fresh == first {
		t.Fatal("New session reused the previous tag's pi agent")
	}
	if !c.order[1].createdAsNew {
		t.Fatal("the new session tag is not marked as new")
	}
}

func TestConversationTagReportsStreamingState(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)
	one := pi.SessionInfo{Path: "/tmp/one.jsonl", ID: "s1", FirstMessage: "First conversation", Modified: time.Now(), Messages: 1}
	two := pi.SessionInfo{Path: "/tmp/two.jsonl", ID: "s2", FirstMessage: "Second conversation", Modified: time.Now(), Messages: 1}
	c.OpenSession(one)
	c.OpenSession(two)
	second := c.CurrentAgent()

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	for _, tag := range c.DisplayTags() {
		if tag.Streaming {
			t.Fatalf("tag %q is streaming before its agent started", tag.Key)
		}
	}

	first.Busy.Set(true)
	tt.Frame()
	tags := c.DisplayTags()
	if !tags[0].Streaming || c.order[0].key != tags[0].Key {
		t.Fatalf("first tag is not marked streaming: %+v", tags)
	}
	if tags[1].Streaming || c.order[1].key != tags[1].Key || second == first {
		t.Fatalf("second tag should not be streaming: %+v", tags)
	}

	first.Busy.Set(false)
	tt.Frame()
	for _, tag := range c.DisplayTags() {
		if tag.Streaming {
			t.Fatalf("tag %q is still streaming after its agent settled", tag.Key)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestConversationTagDoneState(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	g := c.CurrentAgent()
	mockSessionAgent(g)

	tags := c.DisplayTags()
	if len(tags) != 1 || tags[0].Done || tags[0].Streaming {
		t.Fatalf("initial tag should be idle: %+v", tags)
	}

	// pi reports its session id and connection notice before any run.
	g.SessionID.Set("s-new")
	g.Entries.Set([]*pi.Entry{{Kind: pi.EntryNotice, Text: ui.NewSignal("Connected")}})
	tags = c.DisplayTags()
	if tags[0].Done {
		t.Fatalf("new tag is done after session id: %+v", tags)
	}

	g.HandleEvent(pi.Event{Type: "agent_start"})
	tags = c.DisplayTags()
	if !tags[0].Streaming || tags[0].Done {
		t.Fatalf("tag while streaming should be streaming only: %+v", tags)
	}

	g.HandleEvent(pi.Event{Type: "agent_settled"})
	tags = c.DisplayTags()
	if tags[0].Streaming || !tags[0].Done {
		t.Fatalf("settled tag is not done: %+v", tags)
	}

	// Resuming a saved session with history is idle, not done.
	old := pi.SessionInfo{Path: "/tmp/old.jsonl", ID: "s1", FirstMessage: "Old", LastMessage: "Old", Modified: time.Now(), Messages: 2}
	c.OpenSession(old)
	g.Entries.Set([]*pi.Entry{
		{Kind: pi.EntryUser, Text: ui.NewSignal("Old")},
		{Kind: pi.EntryAssistant, Text: ui.NewSignal("Reply")},
	})
	tags = c.DisplayTags()
	if tags[0].Done || tags[0].Streaming {
		t.Fatalf("resumed tag should be idle: %+v", tags)
	}
}

func TestConversationTagClickSwitchesShownAgent(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)
	old1 := pi.SessionInfo{Path: "/tmp/old1.jsonl", ID: "old1", FirstMessage: "First conversation", Modified: time.Now(), Messages: 1}
	old2 := pi.SessionInfo{Path: "/tmp/old2.jsonl", ID: "old2", FirstMessage: "Second conversation", Modified: time.Now(), Messages: 1}
	c.OpenSession(old1)
	c.OpenSession(old2)
	second := c.CurrentAgent()

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	if err := tt.Click("First conversation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if c.CurrentAgent() != first {
		t.Fatal("clicking the first tag did not show its agent")
	}
	if err := tt.Click("Second conversation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if c.CurrentAgent() != second {
		t.Fatal("clicking the second tag did not show its agent")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestClickingStatsListsPromptsAndJumps(t *testing.T) {
	a := newTestApp()
	g := testAgent(a)
	entries := make([]*pi.Entry, 0, 40)
	for i := 0; i < 40; i++ {
		entries = append(entries, &pi.Entry{
			ID:   i + 1,
			Kind: pi.EntryUser,
			Text: ui.NewSignal(fmt.Sprintf("prompt %02d", i)),
			Done: ui.NewSignal(true),
		})
	}
	g.Entries.Set(entries)
	g.Stats.Set(pi.StatsInfo{Tokens: "1k tokens", Context: "10%"})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if first, _ := a.lists[g].Visible(); first == 0 {
		t.Fatalf("transcript starts at the top; cannot tell a jump from no jump")
	}
	if err := tt.Click("1k tokens 10%"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Jump to prompt") {
		t.Fatalf("clicking stats did not open the prompt menu: %q", tt.Texts())
	}
	pane, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation sub-window in %q", tt.Texts())
	}
	if r, ok := tt.Find("Jump to prompt"); !ok || !centered(r, pane.Bounds) {
		t.Errorf("the prompt menu is not horizontally centered in its sub-window: %v in %v", r, pane.Bounds)
	}
	if !tt.HasText("prompt 00") {
		t.Fatalf("prompt menu does not list the session's prompts: %q", tt.Texts())
	}
	if err := tt.Click("prompt 00"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("Jump to prompt") {
		t.Error("choosing a prompt left the menu open")
	}
	first, _ := a.lists[g].Visible()
	if first != 0 {
		t.Fatalf("jumping to the first prompt left row %d at the top", first)
	}
	if !tt.HasText("prompt 00") {
		t.Fatalf("jumped-to prompt is not shown: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
	if fx := tt.StaticEffects(); len(fx) > 0 {
		t.Errorf("static effects at %v", fx)
	}
}

func TestConversationTagContextMenu(t *testing.T) {
	menu := []string{"Close", "Close Others", "Close to the Right", "Close All"}
	for _, tc := range []struct {
		name   string
		choose string
		want   []string
	}{
		{"Close", "Close", []string{"First", "Third"}},
		{"Close Others", "Close Others", []string{"Second"}},
		{"Close to the Right", "Close to the Right", []string{"First", "Second"}},
		{"Close All", "Close All", []string{"New session"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			c := a.primaryConversation()
			c.order = nil
			c.agents = map[string]*pi.Agent{}
			for i, prompt := range []string{"First", "Second", "Third"} {
				info := pi.SessionInfo{
					Path:         fmt.Sprintf("/tmp/s%d.jsonl", i),
					ID:           fmt.Sprintf("s%d", i),
					FirstMessage: prompt,
					LastMessage:  prompt,
				}
				c.addTag(c.newAgent(), info, false, i == 0)
			}

			tt := ui.NewTester(a.view, 980, 760)
			tt.Frame()
			if err := tt.RightClick("Second"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if tt.SystemMenu() != nil || tt.Menu() != nil {
				t.Fatal("session tag menu is the system's, want one drawn in the window")
			}
			for _, label := range menu {
				if !tt.HasExactText(label) {
					t.Fatalf("session tag menu missing %q: %q", label, tt.Texts())
				}
			}
			if err := tt.Click(tc.choose); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			var got []string
			for _, tag := range c.order {
				got = append(got, sessionTagPromptLabel(c.TagPrompt(tag.key)))
			}
			if len(got) != len(tc.want) {
				t.Fatalf("tags after %s = %q, want %q", tc.name, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("tags after %s = %q, want %q", tc.name, got, tc.want)
				}
			}
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("signals read once at %v", u)
			}
		})
	}
}

func TestForkSwitchForksSelectedPromptIntoNewTag(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	g := c.CurrentAgent()
	oldKey := c.order[0].key

	entries := []*pi.Entry{
		{ID: 1, Kind: pi.EntryUser, Text: ui.NewSignal("first prompt"), Done: ui.NewSignal(true)},
		{ID: 2, Kind: pi.EntryAssistant, Text: ui.NewSignal("first answer"), Done: ui.NewSignal(true)},
		{ID: 3, Kind: pi.EntryUser, Text: ui.NewSignal("second prompt"), Done: ui.NewSignal(true)},
	}
	g.Entries.Set(entries)
	g.Stats.Set(pi.StatsInfo{Tokens: "1k tokens", Context: "10%"})
	g.SessionID.Set("src")
	g.SessionPath.Set("/tmp/src.jsonl")

	var forkFields map[string]any
	var promptFields map[string]any
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "prompt":
			promptFields = fields
			done(okResponse(cmdType, map[string]any{"disposition": "started"}), nil)
		case "get_fork_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{
				map[string]any{"entryId": "e1", "text": "first prompt"},
				map[string]any{"entryId": "e3", "text": "second prompt"},
			}}), nil)
		case "fork":
			forkFields = fields
			done(okResponse(cmdType, map[string]any{"text": "second prompt", "cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{
				map[string]any{"role": "user", "content": "first prompt"},
				map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": "first answer"},
				}},
				map[string]any{"role": "user", "content": "second prompt"},
			}}), nil)
		case "get_state":
			done(okResponse(cmdType, map[string]any{
				"sessionId": "forked", "sessionFile": "/tmp/forked.jsonl",
			}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("1k tokens 10%"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if err := tt.Click("fork"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	title, ok := tt.Find("Jump to prompt")
	if !ok {
		t.Fatalf("missing prompt list title: %q", tt.Texts())
	}
	sw, ok := tt.Find("fork")
	if !ok {
		t.Fatalf("missing fork switch: %q", tt.Texts())
	}
	if sw.X < title.X || sw.Y > title.Y+title.H {
		t.Errorf("fork switch is not at the top right of the prompt list: switch %v, title %v", sw, title)
	}

	if err := tt.Click("second prompt"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if forkFields == nil || forkFields["entryId"] != "e3" {
		t.Fatalf("fork fields = %v", forkFields)
	}
	if len(c.order) != 2 {
		t.Fatalf("tags after fork = %d, want 2", len(c.order))
	}
	if c.order[0].key != oldKey || c.order[0].agent != g {
		t.Fatalf("original tag changed: key %q agent %v", c.order[0].key, c.order[0].agent == g)
	}
	newKey := c.order[1].key
	if c.Active.Peek() != newKey {
		t.Fatalf("forked tag is not active: active %q, tags %v", c.Active.Peek(), c.order)
	}
	forked := c.CurrentAgent()
	if forked == g {
		t.Fatal("the forked tag reused the original tag's agent")
	}
	if got := forked.Input.Peek(); got != "second prompt" {
		t.Errorf("composer = %q, want the forked prompt", got)
	}
	if !tt.HasText("first prompt") || !tt.HasText("first answer") {
		t.Fatalf("forked history missing: %q", tt.Texts())
	}

	tt.Type(" again")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	if promptFields == nil || promptFields["message"] != "second prompt again" {
		t.Fatalf("submitted prompt fields = %v", promptFields)
	}
}

func TestConversationMadeDuringRenderWritesNoSignal(t *testing.T) {
	a := newTestApp()
	delete(a.convs, defaultPaneKey)
	delete(a.agents, defaultPaneKey)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("signals written during render at %v", w)
	}
	if c := a.primaryConversation(); c == nil || len(c.order) != 1 {
		t.Fatalf("conversation made during render = %+v", c)
	}
}

func TestClosingBusySessionTagWaitsForSettle(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)

	old := pi.SessionInfo{Path: "/tmp/old.jsonl", ID: "old", FirstMessage: "Old", Modified: time.Now(), Messages: 1}
	c.OpenSession(old)
	c.NewSession()
	second := c.CurrentAgent()
	key := c.order[1].key

	second.HandleEvent(pi.Event{Type: "agent_start"})
	c.CloseSessionTag(key)
	if len(c.order) != 1 || c.order[0].agent != first {
		t.Fatalf("closing busy tag left tags %+v", c.order)
	}
	if second.Closing {
		t.Fatal("closing a busy tag shut its pi down before the run settled")
	}
	if _, ok := a.retiring[second]; !ok {
		t.Fatal("busy closed tag is not tracked as retiring")
	}

	second.HandleEvent(pi.Event{Type: "agent_settled"})
	if !second.Closing {
		t.Fatal("settled retiring tag did not start pi shutdown")
	}
	if _, ok := a.retiring[second]; ok {
		t.Fatal("settled retiring tag is still tracked")
	}
}

func TestReopeningClosedBusySessionReclaimsLiveAgent(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	g := c.CurrentAgent()
	mockSessionAgent(g)
	s := pi.SessionInfo{Path: "/tmp/live.jsonl", ID: "live", FirstMessage: "Live", Modified: time.Now(), Messages: 1}
	g.Sessions.Set([]pi.SessionInfo{s})
	c.OpenSession(s)
	g.SessionID.Set(s.ID)
	g.SessionPath.Set(s.Path)

	g.HandleEvent(pi.Event{Type: "agent_start"})
	g.HandleEvent(pi.Event{Type: "message_start", Message: raw(map[string]any{"role": "assistant"})})
	g.HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_start", ContentIndex: 0}})
	g.HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "first "}})

	c.CloseSessionTag(c.order[0].key)
	if _, ok := a.retiring[g]; !ok {
		t.Fatal("closing the busy tag did not leave its agent retiring")
	}

	c.OpenSession(s)
	if c.CurrentAgent() != g {
		t.Fatal("reopening the running session started a second pi instead of reclaiming the agent")
	}
	if len(c.order) != 1 || c.order[0].key != c.Active.Peek() {
		t.Fatalf("reopened tags = %+v, active %q", c.order, c.Active.Peek())
	}
	if g.Closing {
		t.Fatal("reclaimed agent is still closing")
	}
	if _, ok := a.retiring[g]; ok {
		t.Fatal("reclaimed agent is still retiring")
	}

	g.HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "second"}})
	var text string
	for _, e := range g.Entries.Peek() {
		if e.Kind == pi.EntryAssistant {
			text = e.Text.Peek()
		}
	}
	if text != "first second" {
		t.Fatalf("stream after reopening = %q, want %q", text, "first second")
	}
}

func TestRestoringClosedBusySessionReclaimsLiveAgent(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	g := c.CurrentAgent()
	mockSessionAgent(g)
	s := pi.SessionInfo{Path: "/tmp/live-restore.jsonl", ID: "live-restore", FirstMessage: "Live", Modified: time.Now(), Messages: 1}
	g.Sessions.Set([]pi.SessionInfo{s})
	c.OpenSession(s)
	g.SessionID.Set(s.ID)
	g.SessionPath.Set(s.Path)

	g.HandleEvent(pi.Event{Type: "agent_start"})
	c.CloseSessionTag(c.order[0].key)

	c2 := newConversation(a, paneKey{Tab: 0, Cell: "restored"}, c.path)
	c2.RestoreSessions([]pi.SessionInfo{s}, s.ID)
	if c2.CurrentAgent() != g {
		t.Fatal("restoring the running session started a second pi instead of reclaiming the agent")
	}
	if len(c2.order) != 1 || c2.order[0].agent != g {
		t.Fatalf("restored tags = %+v", c2.order)
	}
	if _, ok := a.retiring[g]; ok || g.Closing {
		t.Fatalf("restored agent still closing=%v retiring=%+v", g.Closing, a.retiring)
	}
}

func TestSessionListClosesWhenAnotherSessionTagIsClicked(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	first := c.CurrentAgent()
	mockSessionAgent(first)
	one := pi.SessionInfo{Path: "/tmp/old1.jsonl", ID: "old1", FirstMessage: "First conversation", Modified: time.Now(), Messages: 1}
	two := pi.SessionInfo{Path: "/tmp/old2.jsonl", ID: "old2", FirstMessage: "Second conversation", Modified: time.Now(), Messages: 1}
	first.Sessions.Set([]pi.SessionInfo{one, two})
	c.OpenSession(one)
	c.OpenSession(two)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Switch session") {
		t.Fatalf("session list did not open: %q", tt.Texts())
	}
	if err := tt.Click("First conversation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if c.CurrentAgent() != first {
		t.Fatal("clicking the first tag did not show its agent")
	}
	if tt.HasText("Switch session") {
		t.Fatalf("session list stayed open after clicking another tag: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

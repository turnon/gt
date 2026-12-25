package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

// conversation is one conversation pane's tags. Each tag owns its own pi
// agent and process, so switching tags switches agents rather than sessions
// inside one pi.
type conversation struct {
	app  *app
	key  paneKey
	path string

	// Active is the key of the tag whose agent the pane shows.
	Active *ui.Signal[string]
	// version changes when tags are added, removed, or rebound, so a memo
	// listing them refreshes even if the agents' own signals did not.
	version *ui.Signal[int]

	order  []*convTag
	agents map[string]*pi.Agent
	seq    int

	// Scroll is where the header's tags scroll sideways.
	Scroll *ui.ScrollState

	reveal *tagActivation
}

// convTag is one tag in a conversation pane's header and the pi agent it
// stands for.
type convTag struct {
	key   string
	agent *pi.Agent
	// info is the session the tag was opened for, until the agent reports
	// its live session state.
	info pi.SessionInfo
	// createdAsNew marks a tag whose pi started a new session of its own, so
	// an empty one can be rebound to a saved session instead of adding yet
	// another tag.
	createdAsNew bool
}

func newConversation(a *app, key paneKey, path string) *conversation {
	// A pane makes its conversation while its body runs, where signals may
	// only be read: the first tag and the initial signal values are set
	// here rather than through addTag, which activates and bumps.
	c := &conversation{
		app:     a,
		key:     key,
		path:    path,
		version: ui.NewSignal(1),
		agents:  map[string]*pi.Agent{},
		Scroll:  ui.NewScrollState(),
		reveal:  newTagActivation(),
	}
	c.seq = 1
	t := &convTag{
		key:          fmt.Sprintf("tag-%d", c.seq),
		agent:        c.newAgent(),
		createdAsNew: true,
	}
	c.Active = ui.NewSignal(t.key)
	c.order = append(c.order, t)
	c.agents[t.key] = t.agent
	a.agents[key] = t.agent
	return c
}

func (c *conversation) newAgent() *pi.Agent {
	g := pi.NewAgent(c.app, c.path)
	g.StartClient = c.app.startPi
	return g
}

func (c *conversation) addTag(g *pi.Agent, info pi.SessionInfo, createdAsNew, activate bool) *convTag {
	c.seq++
	t := &convTag{
		key:          fmt.Sprintf("tag-%d", c.seq),
		agent:        g,
		info:         info,
		createdAsNew: createdAsNew,
	}
	c.order = append(c.order, t)
	c.agents[t.key] = g
	if activate {
		c.activateTag(t.key)
	}
	c.bump()
	return t
}

func (c *conversation) bump() {
	c.version.Set(c.version.Peek() + 1)
}

func (c *conversation) tagByKey(key string) *convTag {
	for _, t := range c.order {
		if t.key == key {
			return t
		}
	}
	return nil
}

func (c *conversation) activeTag() *convTag {
	return c.tagByKey(c.Active.Peek())
}

func (c *conversation) CurrentAgent() *pi.Agent {
	return c.agents[c.Active.Peek()]
}

// ShownAgent is the active agent, subscribing to Active so a pane redraws
// when the chosen tag changes.
func (c *conversation) ShownAgent() *pi.Agent {
	return c.agents[c.Active.Get()]
}

func (c *conversation) hasAgent(g *pi.Agent) bool {
	for _, t := range c.order {
		if t.agent == g {
			return true
		}
	}
	return false
}

func (c *conversation) tagInfo(t *convTag) pi.SessionInfo {
	return pi.MergeSessionInfo(t.info, t.agent.TagInfo())
}

func (c *conversation) DisplayTags() []pi.SessionTag {
	c.version.Get()
	tags := make([]pi.SessionTag, 0, len(c.order))
	for _, t := range c.order {
		tags = append(tags, pi.SessionTag{
			Key:       t.key,
			Info:      c.tagInfo(t),
			Streaming: t.agent.Busy.Get(),
			Done:      t.agent.Done.Get(),
		})
	}
	return tags
}

func (c *conversation) TagActive(key string) bool {
	return c.Active.Get() == key
}

func (c *conversation) TagPrompt(key string) string {
	c.version.Get()
	t := c.tagByKey(key)
	if t == nil {
		return ""
	}
	return pi.SessionPrompt(c.tagInfo(t))
}

func (c *conversation) ActivateSessionTag(key string) {
	if _, ok := c.agents[key]; !ok {
		return
	}
	c.dismissSessionSheet()
	c.activateTag(key)
	c.app.saveOpened()
}

// dismissSessionSheet closes this pane's session menu, as a press on one of
// its header tags would: the tag sits inside the menu's anchor, so the
// popover does not see the press as outside and would otherwise stay open.
func (c *conversation) dismissSessionSheet() {
	if sh := c.app.sheets[c.key]; sh != nil && sh.session.Peek() {
		sh.session.Set(false)
	}
}

func (c *conversation) activateTag(key string) {
	g, ok := c.agents[key]
	if !ok {
		return
	}
	c.reveal.activate(key)
	c.Active.Set(key)
	c.app.agents[c.key] = g
}

// emptyNew reports whether a tag created for a new session has not been used
// yet, so it can be replaced by a saved session without wasting another pi.
func (c *conversation) emptyNew(t *convTag) bool {
	return t.createdAsNew && !t.agent.HasConversation() && t.agent.SessionName.Peek() == ""
}

// RestoreSessions fills a freshly made conversation pane with the sessions
// opened.json saved for it, reclaiming agents still running those sessions
// and binding new agents to their sessions once they start.
func (c *conversation) RestoreSessions(infos []pi.SessionInfo, activeID string) {
	if len(infos) == 0 {
		return
	}
	tagsByID := map[string]string{}
	start := 0
	if t := c.activeTag(); t != nil && c.emptyNew(t) {
		s := infos[0]
		if g := c.app.reclaimAgent(s); g != nil {
			old := t.agent
			t.agent = g
			c.agents[t.key] = g
			c.app.agents[c.key] = g
			c.app.releaseAgent(old, pi.SessionInfo{})
		} else {
			t.agent.InitialSession = &s
		}
		t.info = s
		t.createdAsNew = false
		if s.ID != "" {
			tagsByID[s.ID] = t.key
		}
		start = 1
	}
	var last *convTag
	for _, info := range infos[start:] {
		info := info
		g := c.app.reclaimAgent(info)
		if g == nil {
			g = c.newAgent()
			g.InitialSession = &info
		}
		last = c.addTag(g, info, false, false)
		if info.ID != "" {
			tagsByID[info.ID] = last.key
		}
	}
	activeKey := ""
	if activeID != "" {
		activeKey = tagsByID[activeID]
	}
	if activeKey == "" && last != nil {
		activeKey = last.key
	}
	if activeKey != "" {
		c.activateTag(activeKey)
	}
	c.bump()
}

// OpenSession shows a saved session in this pane, activating its tag if it
// is already open, reclaiming its retiring agent when still running, and
// otherwise starting a separate pi for it.
func (c *conversation) OpenSession(s pi.SessionInfo) {
	defer c.app.saveOpened()
	for _, t := range c.order {
		if pi.SameSession(c.tagInfo(t), s) {
			c.activateTag(t.key)
			return
		}
	}
	if g := c.app.reclaimAgent(s); g != nil {
		if t := c.activeTag(); t != nil && c.emptyNew(t) {
			old := t.agent
			oldInfo := c.tagInfo(t)
			t.agent = g
			t.info = s
			t.createdAsNew = false
			c.agents[t.key] = g
			c.activateTag(t.key)
			c.app.releaseAgent(old, oldInfo)
			c.bump()
			return
		}
		c.addTag(g, s, false, true)
		return
	}
	if t := c.activeTag(); t != nil && c.emptyNew(t) {
		t.info = s
		t.createdAsNew = false
		t.agent.SwitchSession(s)
		c.bump()
		return
	}
	g := c.newAgent()
	g.InitialSession = &s
	c.addTag(g, s, false, true)
}

// agentSnapshot is one agent's visible conversation state, kept so an
// offline fork can hand its loaded state to a new tag and put the source
// agent back to the session it was showing.
type agentSnapshot struct {
	connected, busy, done               bool
	fatal                               string
	entries                             []*pi.Entry
	input                               string
	modelKey, modelLabel                string
	models                              []pi.ModelInfo
	thinking                            string
	thinkingLevels                      []string
	sessionID, sessionPath, sessionName string
	sessions                            []pi.SessionInfo
	sessionTags                         []pi.SessionTag
	stats                               pi.StatsInfo
	queueLine                           string
	widgets                             []string
}

func snapshotAgent(g *pi.Agent) agentSnapshot {
	return agentSnapshot{
		connected:      g.Connected.Peek(),
		busy:           g.Busy.Peek(),
		done:           g.Done.Peek(),
		fatal:          g.Fatal.Peek(),
		entries:        g.Entries.Peek(),
		input:          g.Input.Peek(),
		modelKey:       g.ModelKey.Peek(),
		modelLabel:     g.ModelLabel.Peek(),
		models:         g.Models.Peek(),
		thinking:       g.Thinking.Peek(),
		thinkingLevels: g.ThinkingLevels.Peek(),
		sessionID:      g.SessionID.Peek(),
		sessionPath:    g.SessionPath.Peek(),
		sessionName:    g.SessionName.Peek(),
		sessions:       g.Sessions.Peek(),
		sessionTags:    g.SessionTags.Peek(),
		stats:          g.Stats.Peek(),
		queueLine:      g.QueueLine.Peek(),
		widgets:        g.Widgets.Peek(),
	}
}

func restoreAgent(g *pi.Agent, snap agentSnapshot) {
	g.Connected.Set(snap.connected)
	g.Busy.Set(snap.busy)
	g.Done.Set(snap.done)
	g.Fatal.Set(snap.fatal)
	g.Entries.Set(snap.entries)
	g.Input.Set(snap.input)
	g.ModelKey.Set(snap.modelKey)
	g.ModelLabel.Set(snap.modelLabel)
	g.Models.Set(snap.models)
	g.Thinking.Set(snap.thinking)
	g.ThinkingLevels.Set(snap.thinkingLevels)
	g.SessionID.Set(snap.sessionID)
	g.SessionPath.Set(snap.sessionPath)
	g.SessionName.Set(snap.sessionName)
	g.Sessions.Set(snap.sessions)
	g.SessionTags.Set(snap.sessionTags)
	g.Stats.Set(snap.stats)
	g.QueueLine.Set(snap.queueLine)
	g.Widgets.Set(snap.widgets)
}

// ForkPrompt forks the session of g at the prompt local entry id names and
// shows the forked session in a new tag, with the forked prompt in its
// composer for editing. A live agent spawns a fresh tag's pi that opens the
// source session and forks it, leaving the original tag untouched; an
// offline agent forks in place and hands the loaded state to the new tag.
func (c *conversation) ForkPrompt(g *pi.Agent, entryID int, text string) {
	var tag *convTag
	for _, t := range c.order {
		if t.agent == g {
			tag = t
			break
		}
	}
	if tag == nil {
		return
	}
	oldInfo := c.tagInfo(tag)
	if c.app.autoStart && g.Connected.Peek() {
		if oldInfo.Path != "" {
			g.FindForkEntry(entryID, text, func(forkID string) {
				if c.tagByKey(tag.key) == nil {
					return
				}
				h := c.newAgent()
				h.InitialFork = &pi.ForkStart{Source: oldInfo, EntryID: forkID, Text: text}
				h.Input.Set(text)
				c.addTag(h, pi.SessionInfo{}, false, true)
				c.app.saveOpened()
			})
			return
		}
		// An in-memory session has no file a new pi could reopen: fork the
		// running pi and let the new tag own it, giving the old tag a fresh
		// agent.
		g.ForkPrompt(entryID, text, func(forkedText string) {
			t := c.tagByKey(tag.key)
			if t == nil || t.agent != g {
				return
			}
			oldAgent := c.newAgent()
			t.agent = oldAgent
			t.info = oldInfo
			t.createdAsNew = oldInfo.ID == "" && oldInfo.Name == "" &&
				oldInfo.FirstMessage == "" && oldInfo.LastMessage == ""
			c.agents[t.key] = oldAgent
			c.addTag(g, pi.SessionInfo{}, false, true)
			if forkedText == "" {
				forkedText = text
			}
			g.Input.Set(forkedText)
			c.app.saveOpened()
			if comp := c.app.composers[g]; comp != nil {
				comp.Focus()
			}
		})
		return
	}

	old := snapshotAgent(g)
	g.ForkPrompt(entryID, text, func(forkedText string) {
		if c.tagByKey(tag.key) == nil {
			return
		}
		h := c.newAgent()
		g.MoveConversationTo(h)
		restoreAgent(g, old)
		c.addTag(h, pi.SessionInfo{}, false, true)
		if forkedText == "" {
			forkedText = text
		}
		h.Input.Set(forkedText)
		c.app.saveOpened()
	})
}

// NewSession adds a tag with a fresh pi process, unless the active tag is
// already an unused new session, in which case its own pi starts another
// session.
func (c *conversation) NewSession() {
	defer c.app.saveOpened()
	if t := c.activeTag(); t != nil && c.emptyNew(t) {
		t.info = pi.SessionInfo{}
		t.agent.NewSession()
		c.bump()
		return
	}
	c.addTag(c.newAgent(), pi.SessionInfo{}, true, true)
}

// CloseSessionTag removes a tag and stops its pi process. Closing the active
// tag activates a neighbor, or a fresh new-session tag when it was the last.
func (c *conversation) CloseSessionTag(key string) {
	c.closeSessionTags(func(k string) bool { return k == key })
}

// CloseOtherSessionTags removes every tag but key, stopping their pi
// processes.
func (c *conversation) CloseOtherSessionTags(key string) {
	if c.tagByKey(key) == nil {
		return
	}
	c.closeSessionTags(func(k string) bool { return k != key })
}

// CloseSessionTagsToRight removes the tags after key, stopping their pi
// processes.
func (c *conversation) CloseSessionTagsToRight(key string) {
	idx := -1
	for i, t := range c.order {
		if t.key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	right := make(map[string]bool, len(c.order)-idx-1)
	for _, t := range c.order[idx+1:] {
		right[t.key] = true
	}
	c.closeSessionTags(func(k string) bool { return right[k] })
}

// CloseAllSessionTags removes every tag, stopping their pi processes.
func (c *conversation) CloseAllSessionTags() {
	c.closeSessionTags(func(string) bool { return true })
}

// closeSessionTags removes the tags remove matches and stops their pi
// processes. Closing the active tag activates a neighbor, or a fresh
// new-session tag when none remains.
func (c *conversation) closeSessionTags(remove func(key string) bool) {
	defer c.app.saveOpened()
	first := -1
	kept := make([]*convTag, 0, len(c.order))
	var removed []*convTag
	for i, t := range c.order {
		if remove(t.key) {
			if first < 0 {
				first = i
			}
			removed = append(removed, t)
			continue
		}
		kept = append(kept, t)
	}
	if len(removed) == 0 {
		return
	}
	c.dismissSessionSheet()
	activeKey := c.Active.Peek()
	activeRemoved := false
	for _, t := range removed {
		if t.key == activeKey {
			activeRemoved = true
		}
		delete(c.agents, t.key)
	}
	c.order = kept
	for _, t := range removed {
		c.app.releaseAgent(t.agent, c.tagInfo(t))
	}
	if activeRemoved {
		if len(c.order) == 0 {
			c.addTag(c.newAgent(), pi.SessionInfo{}, true, true)
			return
		}
		next := c.order[min(first, len(c.order)-1)]
		c.activateTag(next.key)
	}
	c.bump()
}

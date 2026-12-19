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
	c := &conversation{
		app:     a,
		key:     key,
		path:    path,
		Active:  ui.NewSignal(""),
		version: ui.NewSignal(0),
		agents:  map[string]*pi.Agent{},
		Scroll:  ui.NewScrollState(),
	}
	c.addTag(c.newAgent(), pi.SessionInfo{}, true, true)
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
	c.activateTag(key)
}

func (c *conversation) activateTag(key string) {
	g, ok := c.agents[key]
	if !ok {
		return
	}
	c.Active.Set(key)
	c.app.agents[c.key] = g
}

// emptyNew reports whether a tag created for a new session has not been used
// yet, so it can be replaced by a saved session without wasting another pi.
func (c *conversation) emptyNew(t *convTag) bool {
	return t.createdAsNew && !t.agent.HasConversation() && t.agent.SessionName.Peek() == ""
}

// OpenSession shows a saved session in this pane, activating its tag if it
// is already open and otherwise starting a separate pi for it.
func (c *conversation) OpenSession(s pi.SessionInfo) {
	for _, t := range c.order {
		if pi.SameSession(c.tagInfo(t), s) {
			c.activateTag(t.key)
			return
		}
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

// NewSession adds a tag with a fresh pi process, unless the active tag is
// already an unused new session, in which case its own pi starts another
// session.
func (c *conversation) NewSession() {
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
		c.app.releaseAgent(t.agent)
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

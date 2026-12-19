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
	t := c.order[idx]
	c.order = append(c.order[:idx], c.order[idx+1:]...)
	delete(c.agents, key)
	if c.Active.Peek() == key {
		if len(c.order) == 0 {
			c.addTag(c.newAgent(), pi.SessionInfo{}, true, true)
		} else {
			next := c.order[min(idx, len(c.order)-1)]
			c.activateTag(next.key)
		}
	}
	c.app.releaseAgent(t.agent)
	c.bump()
}

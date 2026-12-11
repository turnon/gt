package main

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// agent is one pi child process, started in a workspace folder, and the
// conversation state its events make. Every conversation pane has its own,
// so two panes can talk to two agents even in one workspace.
type agent struct {
	a    *app
	key  paneKey
	path string

	// sessionsDir is where pi stores this workspace's sessions, for the
	// status bar's session panel.
	sessionsDir string

	// started guards the RPC child and its goroutines; closing says the app
	// is shutting down, so the child's exit is expected.
	started bool
	closing bool
	client  *Client

	// exec sends one command. The real one queues it on the agent's worker
	// so the main thread, which answers extension dialogs, never waits for
	// pi.
	exec func(cmdType string, fields map[string]any, done func(*Response, error))

	// replyHook sees extension UI answers before they go to pi, for tests.
	replyHook func(id string, payload map[string]any)

	queue       chan func()
	queueMu     sync.Mutex
	queueClosed bool
	drained     chan struct{}

	// next numbers this conversation's rows, so its list has stable keys.
	next int

	connected *ui.Signal[bool]
	fatal     *ui.Signal[string]

	entries *ui.Signal[[]*entry]
	input   *ui.Signal[string]
	busy    *ui.Signal[bool]

	modelKey   *ui.Signal[string]
	modelLabel *ui.Signal[string]
	models     *ui.Signal[[]modelInfo]

	thinking       *ui.Signal[string]
	thinkingLevels *ui.Signal[[]string]

	sessionID   *ui.Signal[string]
	sessionPath *ui.Signal[string]
	sessionName *ui.Signal[string]
	sessions    *ui.Signal[[]sessionInfo]
	stats       *ui.Signal[statsInfo]
	queueLine   *ui.Signal[string]
	statuses    *ui.Signal[map[string]string]
	widgets     *ui.Signal[[]string]

	// Streaming state of the assistant message being received.
	textEntries  map[int]*entry
	thinkEntries map[int]*entry
	toolEntries  map[string]*entry
	liveBash     *entry

	list     *ui.ListElement[*entry, int]
	composer *ui.TextAreaElement

	runStart time.Time
	runUsage Usage
	haveUse  bool
}

// newAgent makes the state of one workspace's conversation. The pi process
// itself starts when the workspace's conversation pane is shown.
func newAgent(a *app, path string) *agent {
	g := &agent{
		a:              a,
		path:           path,
		sessionsDir:    sessionsDirForCwd(path),
		connected:      ui.NewSignal(false),
		fatal:          ui.NewSignal(""),
		entries:        ui.NewSignalFunc[[]*entry](nil, nil),
		input:          ui.NewSignal(""),
		busy:           ui.NewSignal(false),
		modelKey:       ui.NewSignal(""),
		modelLabel:     ui.NewSignal("model"),
		models:         ui.NewSignalFunc[[]modelInfo](nil, nil),
		thinking:       ui.NewSignal(""),
		thinkingLevels: ui.NewSignalFunc[[]string](nil, nil),
		sessionID:      ui.NewSignal(""),
		sessionPath:    ui.NewSignal(""),
		sessionName:    ui.NewSignal(""),
		sessions:       ui.NewSignalFunc[[]sessionInfo](nil, nil),
		stats:          ui.NewSignal(statsInfo{}),
		queueLine:      ui.NewSignal(""),
		statuses:       ui.NewSignalFunc(map[string]string{}, nil),
		widgets:        ui.NewSignalFunc[[]string](nil, nil),
		queue:          make(chan func(), 64),
		drained:        make(chan struct{}),
		textEntries:    map[int]*entry{},
		thinkEntries:   map[int]*entry{},
		toolEntries:    map[string]*entry{},
	}
	g.exec = g.remoteCommand
	// The worker runs before pi does, so the queue drains cleanly even for a
	// pane that never started its agent.
	go g.worker()
	return g
}

// start launches pi in this workspace and the goroutines that deliver its
// records to the main thread. It runs once, from the view.
func (g *agent) start() {
	if g.started || g.closing || g.a.closing || !g.a.autoStart {
		return
	}
	g.started = true
	if err := g.a.workspaceErr; err != "" {
		g.pushError("workspaces: %s", err)
	}
	if g.path == "" {
		g.fatal.Set("no workspace folder")
		return
	}

	client, err := StartRPC(g.a.cfg.piBin, g.a.cfg.piArgs, g.path)
	if err != nil {
		g.fatal.Set(err.Error())
		g.pushError("could not start pi: %v", err)
		return
	}
	g.client = client
	g.connected.Set(true)
	g.pushNotice("Connected to %s %s in %s", g.a.cfg.piBin, strings.Join(g.a.cfg.piArgs, " "), g.path)

	go g.readEvents()
	g.refreshState()
	g.refreshModels()
	g.refreshThinkingLevels()
	g.refreshStats()
	g.refreshSessions()
}

// readEvents hands pi's events, UI requests, and exit to the main thread.
func (g *agent) readEvents() {
	c := g.client
	go func() {
		for ev := range c.Events {
			ev := ev
			g.a.post(func() { g.handleEvent(ev) })
		}
	}()
	go func() {
		for req := range c.UI {
			req := req
			g.a.post(func() { g.handleUI(req) })
		}
	}()
	go func() {
		<-c.ReadDone
		g.a.post(g.disconnected)
	}()
}

func (g *agent) disconnected() {
	if g.closing || g.a.closing {
		return
	}
	g.connected.Set(false)
	g.busy.Set(false)
	g.pushError("pi exited")
}

func (g *agent) remoteCommand(cmdType string, fields map[string]any, done func(*Response, error)) {
	job := func() {
		if g.client == nil {
			if done != nil {
				g.a.post(func() { done(nil, errors.New("pi is not running")) })
			}
			return
		}
		resp, err := g.client.Command(cmdType, fields)
		if done != nil {
			g.a.post(func() { done(resp, err) })
		}
	}
	g.enqueue(job)
}

func (g *agent) enqueue(job func()) {
	g.queueMu.Lock()
	defer g.queueMu.Unlock()
	if g.queueClosed {
		return
	}
	g.queue <- job
}

func (g *agent) worker() {
	for job := range g.queue {
		job()
	}
	close(g.drained)
}

// shutdown stops taking work, lets queued commands finish, and closes pi.
func (g *agent) shutdown() {
	g.queueMu.Lock()
	if !g.queueClosed {
		g.queueClosed = true
		close(g.queue)
	}
	g.queueMu.Unlock()

	select {
	case <-g.drained:
	case <-time.After(5 * time.Second):
	}
	if g.client != nil {
		g.client.Close()
	}
}

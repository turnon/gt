package pi

import (
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// Host is what an agent needs from the window: the main thread, the command
// line it was started with, and the dialogs and toasts its commands raise.
// The app implements it, so rendering stays out of this package.
type Host interface {
	Post(func())
	AutoStart() bool
	ClosingApp() bool
	Verbose() bool
	StreamingBehavior() string
	PiCommand() (bin string, args []string)
	WorkspaceError() string

	Toast(message string)
	Notify(kind, message string)
	SetWindowTitle(title string)
	ShowInfo(title, body string)
	Quit()
	CloseNameDialog()
	RefreshGitStatus()
	ConfiguredModels() []string
	ListSessions(cwd string) []SessionInfo
	SessionsChanged()
	AgentSettled(*Agent)

	OpenPicker(title string, items []PickItem)
	SetSheetAgent(*Agent)
	OpenModelSheet(*Agent)
	OpenThinkingSheet(*Agent)
	OpenSessionSheet(*Agent)
	AskUI(*Agent, ExtensionUIRequest)
}

// Agent is one pi child process, started in a workspace folder, and the
// conversation state its events make. Every conversation tag has its own, so
// one pane's tags and different panes can all talk to separate agents.
type Agent struct {
	host Host
	Path string

	// started guards the RPC child and its goroutines; Closing says the app
	// is shutting down, so the child's exit is expected. pendingClose says a
	// close was requested while a run was in progress, so shutdown waits for
	// agent_settled so the reply can finish first.
	started      bool
	Closing      bool
	pendingClose bool
	client       RPCConn
	shutdownOnce sync.Once

	// InitialSession, when set before Start, binds this pi process to a saved
	// session once it is running instead of using the default new session.
	InitialSession *SessionInfo

	// InitialFork, when set before Start, opens a saved session and forks it
	// at a user prompt, so a new tag can show the forked history.
	InitialFork *ForkStart

	// StartClient opens the connection to pi in a workspace folder. The app
	// sets it to a local child process or to a server's agent.
	StartClient func(dir string) (RPCConn, error)

	// Exec sends one command. The real one queues it on the agent's worker
	// so the main thread, which answers extension dialogs, never waits for
	// pi.
	Exec func(cmdType string, fields map[string]any, done func(*Response, error))

	// ReplyHook sees extension UI answers before they go to pi, for tests.
	ReplyHook func(id string, payload map[string]any)

	// ScrollToEnd brings the conversation's last row into view. The app sets
	// it when it builds the transcript list.
	ScrollToEnd func()

	queue       chan func()
	queueMu     sync.Mutex
	queueClosed bool
	drained     chan struct{}

	// next numbers this conversation's rows, so its list has stable keys.
	next int
	// group is the box rows now belong to, and loopActive keeps prompts
	// sent while a loop runs (steering or follow-up) in that same box.
	group      int
	loopActive bool

	Connected *ui.Signal[bool]
	Fatal     *ui.Signal[string]

	Entries *ui.Signal[[]*Entry]
	Input   *ui.Signal[string]
	Busy    *ui.Signal[bool]
	// Done says a live run has settled since this agent's session was opened,
	// so its tag shows as completed rather than new or resumed.
	Done *ui.Signal[bool]

	ModelKey   *ui.Signal[string]
	ModelLabel *ui.Signal[string]
	Models     *ui.Signal[[]ModelInfo]

	Thinking       *ui.Signal[string]
	ThinkingLevels *ui.Signal[[]string]

	SessionID   *ui.Signal[string]
	SessionPath *ui.Signal[string]
	SessionName *ui.Signal[string]
	Sessions    *ui.Signal[[]SessionInfo]
	// SessionTags are the sessions picked into the conversation header,
	// and dismissedTags the tags the user closed so the active session does
	// not put its tag back before it is picked again.
	SessionTags   *ui.Signal[[]SessionTag]
	dismissedTags map[string]bool
	Stats         *ui.Signal[StatsInfo]
	QueueLine     *ui.Signal[string]
	Widgets       *ui.Signal[[]string]

	// SessionTagScroll is where the header's session tags scroll sideways.
	SessionTagScroll *ui.ScrollState

	// Streaming state of the assistant message being received.
	textEntries  map[int]*Entry
	thinkEntries map[int]*Entry
	toolEntries  map[string]*Entry

	// localEchoes are prompts this app already showed in the transcript
	// when it sent them idle, so pi's message_start for them adds no
	// duplicate. Prompts sent while busy are not echoed: they show in the
	// queue line and join the transcript when pi delivers them.
	localEchoes []string
	liveBash    *Entry

	runStart time.Time
	runUsage Usage
	haveUse  bool

	// sessionReasoning is the session's reported reasoning tokens, tracked
	// from loaded history and live assistant messages because
	// get_session_stats does not include the reasoning split.
	sessionReasoning int
}

// NewAgent makes the state of one conversation tag. The pi process itself
// starts when the tag's conversation pane is shown.
func NewAgent(host Host, path string) *Agent {
	g := &Agent{
		host:           host,
		Path:           path,
		Connected:      ui.NewSignal(false),
		Fatal:          ui.NewSignal(""),
		Entries:        ui.NewSignalFunc[[]*Entry](nil, nil),
		Input:          ui.NewSignal(""),
		Busy:           ui.NewSignal(false),
		Done:           ui.NewSignal(false),
		ModelKey:       ui.NewSignal(""),
		ModelLabel:     ui.NewSignal("model"),
		Models:         ui.NewSignalFunc[[]ModelInfo](nil, nil),
		Thinking:       ui.NewSignal(""),
		ThinkingLevels: ui.NewSignalFunc[[]string](nil, nil),
		SessionID:      ui.NewSignal(""),
		SessionPath:    ui.NewSignal(""),
		SessionName:    ui.NewSignal(""),
		Sessions:       ui.NewSignalFunc[[]SessionInfo](nil, nil),
		SessionTags:    ui.NewSignalFunc[[]SessionTag](nil, SessionTagEqual),
		dismissedTags:  map[string]bool{},
		Stats:          ui.NewSignal(StatsInfo{}),
		QueueLine:      ui.NewSignal(""),
		Widgets:        ui.NewSignalFunc[[]string](nil, nil),
		queue:          make(chan func(), 64),
		drained:        make(chan struct{}),
		textEntries:    map[int]*Entry{},
		thinkEntries:   map[int]*Entry{},
		toolEntries:    map[string]*Entry{},

		SessionTagScroll: ui.NewScrollState(),
	}
	g.Exec = g.remoteCommand
	g.StartClient = func(dir string) (RPCConn, error) {
		bin, args := host.PiCommand()
		return StartRPC(bin, args, dir)
	}
	// The worker runs before pi does, so the queue drains cleanly even for a
	// pane that never started its agent.
	go g.worker()
	return g
}

// Start launches pi in this workspace and the goroutines that deliver its
// records to the main thread. It runs once, from the view.
func (g *Agent) Start() {
	if g.started || g.Closing || g.pendingClose || g.host.ClosingApp() || !g.host.AutoStart() {
		return
	}
	g.started = true
	if err := g.host.WorkspaceError(); err != "" {
		g.pushError("workspaces: %s", err)
	}
	if g.Path == "" {
		g.Fatal.Set("no workspace folder")
		return
	}

	client, err := g.StartClient(g.Path)
	if err != nil {
		g.Fatal.Set(err.Error())
		g.pushError("could not start pi: %v", err)
		return
	}
	g.client = client
	g.Connected.Set(true)
	g.pushNotice("Connected in %s", g.Path)

	go g.readEvents()
	g.refreshModels()
	g.refreshThinkingLevels()
	if f := g.InitialFork; f != nil {
		g.InitialFork = nil
		g.startFork(*f)
		return
	}
	if s := g.InitialSession; s != nil && s.Path != "" {
		g.SwitchSession(*s)
		return
	}
	g.refreshState()
	g.refreshStats()
	g.refreshSessions()
}

// readEvents hands pi's events, UI requests, and exit to the main thread.
func (g *Agent) readEvents() {
	c := g.client
	go func() {
		for ev := range c.EventsChan() {
			ev := ev
			g.host.Post(func() { g.HandleEvent(ev) })
		}
	}()
	go func() {
		for req := range c.UIChan() {
			req := req
			g.host.Post(func() { g.HandleUI(req) })
		}
	}()
	go func() {
		<-c.ReadDoneChan()
		g.host.Post(g.disconnected)
	}()
}

func (g *Agent) disconnected() {
	if g.pendingClose {
		g.pendingClose = false
		g.Closing = true
		go g.Shutdown()
		g.host.AgentSettled(g)
		return
	}
	if g.Closing || g.host.ClosingApp() {
		return
	}
	g.Connected.Set(false)
	g.Busy.Set(false)
	g.pushError("pi exited")
}

func (g *Agent) remoteCommand(cmdType string, fields map[string]any, done func(*Response, error)) {
	job := func() {
		if g.client == nil {
			if done != nil {
				g.host.Post(func() { done(nil, errors.New("pi is not running")) })
			}
			return
		}
		resp, err := g.client.Command(cmdType, fields)
		if done != nil {
			g.host.Post(func() { done(resp, err) })
		}
	}
	g.enqueue(job)
}

func (g *Agent) enqueue(job func()) {
	g.queueMu.Lock()
	defer g.queueMu.Unlock()
	if g.queueClosed {
		return
	}
	g.queue <- job
}

func (g *Agent) worker() {
	for job := range g.queue {
		job()
	}
	close(g.drained)
}

// MoveConversationTo moves the conversation state and signals of g onto dst,
// leaving g with fresh empty signals. It lets a newly added tag take over a
// conversation whose state was loaded on another agent while the original
// tag keeps its own session.
func (g *Agent) MoveConversationTo(dst *Agent) {
	dst.Connected, g.Connected = g.Connected, dst.Connected
	dst.Fatal, g.Fatal = g.Fatal, dst.Fatal
	dst.Entries, g.Entries = g.Entries, dst.Entries
	dst.Input, g.Input = g.Input, dst.Input
	dst.Busy, g.Busy = g.Busy, dst.Busy
	dst.Done, g.Done = g.Done, dst.Done
	dst.ModelKey, g.ModelKey = g.ModelKey, dst.ModelKey
	dst.ModelLabel, g.ModelLabel = g.ModelLabel, dst.ModelLabel
	dst.Models, g.Models = g.Models, dst.Models
	dst.Thinking, g.Thinking = g.Thinking, dst.Thinking
	dst.ThinkingLevels, g.ThinkingLevels = g.ThinkingLevels, dst.ThinkingLevels
	dst.SessionID, g.SessionID = g.SessionID, dst.SessionID
	dst.SessionPath, g.SessionPath = g.SessionPath, dst.SessionPath
	dst.SessionName, g.SessionName = g.SessionName, dst.SessionName
	dst.Sessions, g.Sessions = g.Sessions, dst.Sessions
	dst.SessionTags, g.SessionTags = g.SessionTags, dst.SessionTags
	dst.Stats, g.Stats = g.Stats, dst.Stats
	dst.QueueLine, g.QueueLine = g.QueueLine, dst.QueueLine
	dst.Widgets, g.Widgets = g.Widgets, dst.Widgets
	dst.SessionTagScroll, g.SessionTagScroll = g.SessionTagScroll, dst.SessionTagScroll

	dst.next, g.next = g.next, 0
	dst.group, g.group = g.group, 0
	dst.loopActive, g.loopActive = g.loopActive, false
	dst.textEntries, g.textEntries = g.textEntries, map[int]*Entry{}
	dst.thinkEntries, g.thinkEntries = g.thinkEntries, map[int]*Entry{}
	dst.toolEntries, g.toolEntries = g.toolEntries, map[string]*Entry{}
	dst.localEchoes, g.localEchoes = g.localEchoes, nil
	dst.liveBash, g.liveBash = g.liveBash, nil
	dst.runStart, g.runStart = g.runStart, time.Time{}
	dst.runUsage, g.runUsage = g.runUsage, Usage{}
	dst.haveUse, g.haveUse = g.haveUse, false
	dst.sessionReasoning, g.sessionReasoning = g.sessionReasoning, 0
	dst.dismissedTags, g.dismissedTags = g.dismissedTags, map[string]bool{}

	dst.Exec = g.Exec
	dst.ReplyHook = g.ReplyHook
	dst.ScrollToEnd = g.ScrollToEnd
}

// ShutdownWhenSettled closes pi once its current run settles, or right away
// when it is idle. It reports whether shutdown was deferred until the run
// settles.
func (g *Agent) ShutdownWhenSettled() bool {
	if g.Closing || g.pendingClose {
		return false
	}
	if g.Busy.Peek() {
		g.pendingClose = true
		return true
	}
	g.Closing = true
	go g.Shutdown()
	return false
}

// Reopen cancels a deferred close so the agent keeps running in a tag that
// is shown again. It reports whether the agent was still openable.
func (g *Agent) Reopen() bool {
	if !g.pendingClose || g.Closing {
		return false
	}
	g.pendingClose = false
	return true
}

// Shutdown stops taking work, lets queued commands finish, and closes pi.
func (g *Agent) Shutdown() {
	g.shutdownOnce.Do(func() {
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
	})
}

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// config is everything the command line decides.
type config struct {
	piBin             string
	piArgs            []string
	cwd               string
	verbose           bool
	streamingBehavior string
}

// app is the window's state: signals the view follows, and the long-lived
// pi child process they describe.
type app struct {
	cfg  config
	win  *mygo.Window
	c    *ui.Context
	md   markdown.Options
	next int

	// sessionsDir is where pi stores this project's sessions, for the sidebar.
	sessionsDir string

	// modelsConfigPath and configuredModels put the models models.json
	// declares at the front of the model list.
	modelsConfigPath string
	configuredModels []string

	// started guards the RPC child and its goroutines.
	started   bool
	autoStart bool
	closing   bool

	client *Client

	// exec sends one command. The real one queues it on a worker so the
	// main thread, which answers extension dialogs, never waits for pi.
	exec func(cmdType string, fields map[string]any, done func(*Response, error))

	// replyHook sees extension UI answers before they go to pi, for tests.
	replyHook func(id string, payload map[string]any)

	queue       chan func()
	queueMu     sync.Mutex
	queueClosed bool
	drained     chan struct{}

	entries *ui.Signal[[]*entry]
	input   *ui.Signal[string]
	busy    *ui.Signal[bool]

	connected *ui.Signal[bool]
	fatal     *ui.Signal[string]

	modelKey   *ui.Signal[string]
	modelLabel *ui.Signal[string]
	models     *ui.Signal[[]modelInfo]

	thinking       *ui.Signal[string]
	thinkingLevels *ui.Signal[[]string]

	sessionID   *ui.Signal[string]
	sessionPath *ui.Signal[string]
	sessionName *ui.Signal[string]
	sessions    *ui.Signal[[]sessionInfo]
	sessionSel  *ui.Signal[string]
	stats       *ui.Signal[statsInfo]
	queueLine   *ui.Signal[string]
	statuses    *ui.Signal[map[string]string]
	widgets     *ui.Signal[[]string]

	// Overlays.
	infoOpen  *ui.Signal[bool]
	infoTitle *ui.Signal[string]
	infoBody  *ui.Signal[string]
	nameOpen  *ui.Signal[bool]
	nameDraft *ui.Signal[string]

	// picker is the model/thinking chooser opened from the composer.
	pickOpen  *ui.Signal[bool]
	pickTitle *ui.Signal[string]
	pickItems *ui.Signal[[]pickItem]

	// modelOpen and thinkingOpen are the choice sheets raised from the
	// status bar, with what is typed in the model sheet's filter.
	modelOpen    *ui.Signal[bool]
	modelQuery   *ui.Signal[string]
	thinkingOpen *ui.Signal[bool]

	pending *ui.Signal[*ExtensionUIRequest]
	uiQueue []ExtensionUIRequest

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

func newApp(cfg config) *app {
	a := &app{
		cfg:            cfg,
		autoStart:      true,
		md:             markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}},
		entries:        ui.NewSignalFunc[[]*entry](nil, nil),
		input:          ui.NewSignal(""),
		busy:           ui.NewSignal(false),
		connected:      ui.NewSignal(false),
		fatal:          ui.NewSignal(""),
		modelKey:       ui.NewSignal(""),
		modelLabel:     ui.NewSignal("model"),
		models:         ui.NewSignalFunc[[]modelInfo](nil, nil),
		thinking:       ui.NewSignal(""),
		thinkingLevels: ui.NewSignalFunc[[]string](nil, nil),
		sessionID:      ui.NewSignal(""),
		sessionPath:    ui.NewSignal(""),
		sessionName:    ui.NewSignal(""),
		sessions:       ui.NewSignalFunc[[]sessionInfo](nil, nil),
		sessionSel:     ui.NewSignal(""),
		stats:          ui.NewSignal(statsInfo{}),
		queueLine:      ui.NewSignal(""),
		statuses:       ui.NewSignalFunc(map[string]string{}, nil),
		widgets:        ui.NewSignalFunc[[]string](nil, nil),
		infoOpen:       ui.NewSignal(false),
		infoTitle:      ui.NewSignal(""),
		infoBody:       ui.NewSignal(""),
		nameOpen:       ui.NewSignal(false),
		nameDraft:      ui.NewSignal(""),
		pickOpen:       ui.NewSignal(false),
		pickTitle:      ui.NewSignal(""),
		pickItems:      ui.NewSignalFunc[[]pickItem](nil, nil),
		modelOpen:      ui.NewSignal(false),
		modelQuery:     ui.NewSignal(""),
		thinkingOpen:   ui.NewSignal(false),
		pending:        ui.NewSignal[*ExtensionUIRequest](nil),
		queue:          make(chan func(), 64),
		drained:        make(chan struct{}),
		textEntries:    map[int]*entry{},
		thinkEntries:   map[int]*entry{},
		toolEntries:    map[string]*entry{},
	}
	a.exec = a.remoteCommand
	a.modelsConfigPath = modelsConfigPath()
	a.configuredModels = configuredModelsFrom(a.modelsConfigPath)
	if cwd, err := os.Getwd(); err == nil {
		a.sessionsDir = sessionsDirForCwd(cwd)
	}
	return a
}

func main() {
	cfg, err := parseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintf(os.Stderr, "gt: %v\n", err)
		os.Exit(2)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "gt: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags(args []string) (config, error) {
	fs := flag.NewFlagSet("gt", flag.ContinueOnError)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "gt — a window for pi's RPC mode")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "Usage: gt [flags] [-- extra pi args]")
		fmt.Fprintln(out, "")
		fs.PrintDefaults()
	}

	bin := fs.String("pi", envOr("GT_PI", envOr("GI_PI", "pi2")), "pi executable to run in RPC mode")
	cwd := fs.String("dir", "", "working directory for pi (default: current directory)")
	provider := fs.String("provider", "", "provider passed to pi")
	model := fs.String("model", "", "model passed to pi")
	name := fs.String("name", "", "session display name passed to pi")
	noSession := fs.Bool("no-session", false, "pass --no-session to pi for an ephemeral session")
	verbose := fs.Bool("verbose", false, "show raw events and full tool output")
	behavior := fs.String("streaming-behavior", "steer", `how to queue input sent while pi is running: "steer" or "followUp"`)

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	behaviorValue := *behavior
	if behaviorValue != "steer" && behaviorValue != "followUp" {
		return config{}, fmt.Errorf(`invalid --streaming-behavior %q (want "steer" or "followUp")`, behaviorValue)
	}

	piArgs := []string{"--mode", "rpc"}
	if *noSession {
		piArgs = append(piArgs, "--no-session")
	}
	if *provider != "" {
		if *model == "" {
			return config{}, errors.New("--provider requires --model")
		}
		piArgs = append(piArgs, "--provider", *provider)
	}
	if *model != "" {
		piArgs = append(piArgs, "--model", *model)
	}
	if *name != "" {
		piArgs = append(piArgs, "--name", *name)
	}
	piArgs = append(piArgs, fs.Args()...)

	return config{
		piBin:             *bin,
		piArgs:            piArgs,
		cwd:               *cwd,
		verbose:           *verbose,
		streamingBehavior: behaviorValue,
	}, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(cfg config) error {
	if cfg.cwd != "" {
		if err := os.Chdir(cfg.cwd); err != nil {
			return fmt.Errorf("chdir %s: %w", cfg.cwd, err)
		}
	}

	a := newApp(cfg)
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "gt",
			Width:     980,
			Height:    760,
			MinWidth:  560,
			MinHeight: 420,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
		a.win.OnClosed(func() {
			a.closing = true
			go a.shutdown()
		})
	})
	return mygo.App.Run()
}

// start launches pi and the goroutines that deliver its records to the
// main thread. It runs once, from the view.
func (a *app) start() {
	if a.started || !a.autoStart {
		return
	}
	a.started = true

	client, err := StartRPC(a.cfg.piBin, a.cfg.piArgs)
	if err != nil {
		a.fatal.Set(err.Error())
		a.pushError("could not start pi: %v", err)
		return
	}
	a.client = client
	a.connected.Set(true)
	a.pushNotice("Connected to %s %s", a.cfg.piBin, strings.Join(a.cfg.piArgs, " "))

	go a.worker()
	go a.readEvents()
	a.refreshState()
	a.refreshModels()
	a.refreshThinkingLevels()
	a.refreshStats()
	a.refreshSessions()
}

func (a *app) readEvents() {
	c := a.client
	go func() {
		for ev := range c.Events {
			ev := ev
			a.post(func() { a.handleEvent(ev) })
		}
	}()
	go func() {
		for req := range c.UI {
			req := req
			a.post(func() { a.handleUI(req) })
		}
	}()
	go func() {
		<-c.ReadDone
		a.post(a.disconnected)
	}()
}

func (a *app) disconnected() {
	if a.closing {
		return
	}
	a.connected.Set(false)
	a.busy.Set(false)
	a.pushError("pi exited")
}

func (a *app) post(fn func()) {
	if a.c == nil {
		return
	}
	a.c.Post(fn)
}

func (a *app) remoteCommand(cmdType string, fields map[string]any, done func(*Response, error)) {
	job := func() {
		if a.client == nil {
			if done != nil {
				a.post(func() { done(nil, errors.New("pi is not running")) })
			}
			return
		}
		resp, err := a.client.Command(cmdType, fields)
		if done != nil {
			a.post(func() { done(resp, err) })
		}
	}
	a.enqueue(job)
}

func (a *app) enqueue(job func()) {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	if a.queueClosed {
		return
	}
	a.queue <- job
}

func (a *app) worker() {
	for job := range a.queue {
		job()
	}
	close(a.drained)
}

// shutdown stops taking work, lets queued commands finish, and closes pi.
func (a *app) shutdown() {
	a.queueMu.Lock()
	if !a.queueClosed {
		a.queueClosed = true
		close(a.queue)
	}
	a.queueMu.Unlock()

	select {
	case <-a.drained:
	case <-time.After(5 * time.Second):
	}
	if a.client != nil {
		a.client.Close()
	}
}

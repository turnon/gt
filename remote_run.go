package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/plugins/terminal"

	"github.com/turnon/gt/remote"
	layout "github.com/turnon/layout/lib"
)

// runServer starts gt as a headless remote server: it opens no window and
// serves the remote protocol on a WebSocket endpoint at cfg.serve.
func runServer(cfg config) error {
	if cfg.cwd != "" {
		if err := os.Chdir(cfg.cwd); err != nil {
			return fmt.Errorf("chdir %s: %w", cfg.cwd, err)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("working directory: %w", err)
	}
	configPath := cfg.configFile()
	serverCfg, cfgErr := loadConfig(configPath, cwd)
	layoutID := serverCfg.ID
	if layoutID == "" {
		layoutID = layout.NewUUID7()
	}
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "gt: %v\n", cfgErr)
	}
	srv := remote.NewServer(remote.Config{Token: cfg.token, PiBin: cfg.piBin, PiArgs: cfg.piArgs, LayoutID: layoutID}, cwd)
	addr := cfg.serve
	if !strings.Contains(addr, ":") {
		addr = ":" + addr
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "gt: serving on ws://%s/ws\n", ln.Addr())
	hs := &http.Server{Handler: srv.Handler()}
	return hs.Serve(ln)
}

// runRemoteClient opens a native window whose files, git, language servers,
// pi agents and terminals all live on a remote server, while its tabs,
// workspaces and layouts are kept in this machine's client configuration.
func runRemoteClient(cfg config) error {
	rc, hello, err := remote.Dial(cfg.connect, cfg.token)
	if err != nil {
		return err
	}
	configPath := cfg.configFile()
	if cfg.configPath == "" {
		cfg.clientLayoutID = hello.LayoutID
		if cfg.clientLayoutID == "" {
			cfg.clientLayoutID = layout.NewUUID7()
		}
		configPath = cfg.configFile()
	}
	wsCfg, workspaceErr := loadConfigWithID(configPath, hello.Cwd, cfg.clientLayoutID)

	a := newApp(cfg)
	a.remote = rc
	a.SetBackend(rc)
	a.lib.SetRemote(remoteEditor{rc})
	a.defaultPath = hello.Cwd
	a.Layout.DefaultWorkspace = hello.Cwd
	a.ConfigPath = configPath
	a.Layout.ConfigPath = configPath
	a.configuredModels = hello.ConfiguredModels
	a.modelsConfigPath = ""
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		return rc.NewTerminalWithShell(dir, a.workspaceShell(dir))
	}
	if workspaceErr != nil {
		a.workspaceErr = workspaceErr.Error()
	}
	a.setConfig(wsCfg)
	if workspaceErr == nil && configPath != "" {
		// Save the normalized file, so an old workspaces-only file gains
		// its tabs and layouts.
		if err := writeConfig(configPath, wsCfg); err != nil && a.workspaceErr == "" {
			a.workspaceErr = err.Error()
		}
	}
	rc.SetLSPDiagnosticsHandler(a.lib.ApplyLanguageDiagnostics)

	setupSystemNotifications()
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "gt — " + workspaceLabel(hello.Cwd),
			Width:     980,
			Height:    760,
			MinWidth:  560,
			MinHeight: 420,
			StateKey:  "client",
			Content:   ui.View(a.view),
		})
		a.win.OnClosed(func() {
			a.closing = true
			a.stopWatches()
			a.saveOpened()
			go a.shutdown()
		})
	})
	err = mygo.App.Run()
	rc.Close()
	return err
}

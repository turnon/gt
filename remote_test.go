package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/remote"
)

func startTestRemote(t *testing.T, cfg remote.Config, cwd string) (string, func()) {
	t.Helper()
	if cfg.PiBin == "" {
		cfg.PiBin = "pi2"
	}
	srv := remote.NewServer(cfg, cwd)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv.Handler()}
	go hs.Serve(ln)
	stop := func() {
		_ = hs.Close()
		_ = ln.Close()
	}
	return "ws://" + ln.Addr().String() + "/ws", stop
}

func TestRemoteClientAppOpensServerFile(t *testing.T) {
	dir := t.TempDir()
	content := "package main // remote editor probe\n"
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	url, stop := startTestRemote(t, remote.Config{}, dir)
	defer stop()
	rc, _, err := remote.Dial(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	cfg := config{piBin: "pi2", streamingBehavior: "steer", configPath: filepath.Join(t.TempDir(), "client.json")}
	a := newApp(cfg)
	a.remote = rc
	a.SetBackend(rc)
	a.autoStart = false
	a.languageServers.Disabled = true
	a.modelsConfigPath = ""
	a.configuredModels = nil
	a.newTerminal = func(string) (*terminal.Terminal, error) { return nil, errNoTerminalTest }
	a.defaultPath = dir
	a.Layout.DefaultWorkspace = dir
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 300 && !tt.HasText("main.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("main.go") {
		t.Fatalf("tree did not show remote file: %q", tt.Texts())
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	waitForAccessText(t, tt, content)
}

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func startTestRemote(t *testing.T, cfg config, cwd string) (string, func()) {
	t.Helper()
	if cfg.piBin == "" {
		cfg.piBin = "pi2"
	}
	srv := newRemoteServer(cfg, cwd)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv.handler()}
	go hs.Serve(ln)
	stop := func() {
		_ = hs.Close()
		_ = ln.Close()
	}
	return "ws://" + ln.Addr().String() + "/ws", stop
}

func TestRemoteBackendFileGitSearch(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	url, stop := startTestRemote(t, config{}, dir)
	defer stop()
	rc, hello, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if hello.Cwd != dir {
		t.Errorf("hello cwd = %q, want %q", hello.Cwd, dir)
	}

	if got, err := rc.ResolveWorkspace("~"); err != nil || got == "" {
		t.Errorf("ResolveWorkspace(~) = %q, %v", got, err)
	}
	if _, err := rc.ResolveWorkspace(filepath.Join(dir, "missing")); err == nil {
		t.Error("ResolveWorkspace of missing folder succeeded")
	}

	entries, err := rc.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !entries[0].Dir || entries[0].Name != "sub" || entries[1].Name != "a.txt" {
		t.Fatalf("ReadDir = %#v", entries)
	}

	st, err := rc.Stat(filepath.Join(dir, "a.txt"))
	if err != nil || st.Dir || st.Size != int64(len("one needle\n")) {
		t.Fatalf("Stat = %#v, %v", st, err)
	}
	if _, err := rc.Stat(filepath.Join(dir, "missing")); err == nil {
		t.Error("Stat of missing file succeeded")
	}

	data, err := rc.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil || string(data) != "one needle\n" {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}
	if err := rc.WriteFileAtomic(filepath.Join(dir, "a.txt"), []byte("one needle\n")); err != nil {
		t.Fatal(err)
	}

	matches, files, err := rc.SearchWorkspace([]string{dir}, "needle", treeSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || files != 1 || matches[0].Rel != "a.txt" {
		t.Fatalf("SearchWorkspace = %#v, %d files, %v", matches, files, err)
	}

	changed, nmatches, nfiles, err := rc.ReplaceWorkspace([]string{dir}, "needle", "pin", treeSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || nmatches != 1 || nfiles != 1 {
		t.Fatalf("ReplaceWorkspace = %#v, %d matches, %d files, %v", changed, nmatches, nfiles, err)
	}
	data, err = rc.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil || string(data) != "one pin\n" {
		t.Fatalf("after replace = %q, %v", data, err)
	}

	if _, ok := rc.ReadReferenceFile(filepath.Join(dir, "a.txt")); !ok {
		t.Error("ReadReferenceFile failed")
	}

	if _, err := exec.LookPath("git"); err == nil {
		run := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		run("init")
		run("config", "user.email", "test@example.com")
		run("config", "user.name", "test")
		run("add", "a.txt")
		run("commit", "-m", "one")
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		changes := rc.GitStatus(dir)
		if changes[filepath.Join(dir, "a.txt")] != changeModified {
			t.Errorf("GitStatus = %#v", changes)
		}
		if base, has := rc.GitHeadText(filepath.Join(dir, "a.txt")); !has || base != "one pin\n" {
			t.Errorf("GitHeadText = %q, %v", base, has)
		}
		commit := rc.GitHeadCommit(dir)
		if commit == "" {
			t.Error("GitHeadCommit empty")
		}
	}
}

func TestRemoteWatchNotifiesFileChanges(t *testing.T) {
	dir := t.TempDir()
	url, stop := startTestRemote(t, config{}, dir)
	defer stop()
	rc, _, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	events := make(chan []mygo.FileEvent, 4)
	errs := make(chan error, 1)
	if err := rc.Watch(dir, func(evs []mygo.FileEvent) { events <- evs }, func() {}, func(err error) { errs <- err }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errs:
		t.Fatal(err)
	case evs := <-events:
		found := false
		for _, ev := range evs {
			if ev.Path == "new.txt" && ev.Op == mygo.FileCreate {
				found = true
			}
		}
		if !found {
			t.Fatalf("events = %#v", evs)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no file event from server watch")
	}
	rc.StopWatch(dir)
}

func TestRemotePiAgent(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(t.TempDir(), "pi-fake")
	body := `#!/bin/sh
printf '{"type":"message_start","message":{"role":"assistant"}}\n'
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
  case "$line" in
    *'"type":"get_state"'*)
      printf '{"type":"response","id":"%s","command":"get_state","success":true,"data":{"sessionId":"s1"}}\n' "$id" ;;
    *)
      printf '{"type":"response","id":"%s","command":"other","success":true}\n' "$id" ;;
  esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	url, stop := startTestRemote(t, config{piBin: script}, dir)
	defer stop()
	rc, _, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	conn, err := rc.StartPi(dir)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-conn.EventsChan():
		if ev.Type != "message_start" {
			t.Errorf("first event = %q", ev.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no pi event")
	}
	resp, err := conn.Command("get_state", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Success || resp.Command != "get_state" || !strings.Contains(string(resp.Data), `"s1"`) {
		t.Fatalf("response = %#v data=%s", resp, resp.Data)
	}
	conn.Close()
	select {
	case <-conn.ReadDoneChan():
	case <-time.After(5 * time.Second):
		t.Fatal("pi connection did not close")
	}
}

func TestRemoteServerTerminal(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	url, stop := startTestRemote(t, config{}, dir)
	defer stop()
	rc, _, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	var started termStartResult
	if err := rc.conn.call("term_start", termStartParams{Dir: dir, Cols: 80, Rows: 24}, &started); err != nil {
		t.Fatal(err)
	}
	if started.ID == "" {
		t.Fatal("term_start returned no id")
	}
	data := make(chan string, 32)
	exited := make(chan int, 1)
	rc.conn.onEvent("term_data", func(raw json.RawMessage) {
		var d termDataData
		if json.Unmarshal(raw, &d) == nil && d.ID == started.ID {
			data <- string(d.Data)
		}
	})
	rc.conn.onEvent("term_exit", func(raw json.RawMessage) {
		var d termExitData
		if json.Unmarshal(raw, &d) == nil && d.ID == started.ID {
			exited <- d.Code
		}
	})
	if err := rc.conn.notify("term_write", termWriteParams{ID: started.ID, Data: []byte("echo GT_TERM_MARKER\n")}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(8 * time.Second)
	var got string
	for !strings.Contains(got, "GT_TERM_MARKER") {
		select {
		case chunk := <-data:
			got += chunk
		case <-deadline:
			t.Fatalf("terminal output %q lacks marker", got)
		}
	}
	if err := rc.conn.notify("term_close", termKeyParams{ID: started.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not exit after term_close")
	}
}

func TestRemoteClientAppOpensServerFile(t *testing.T) {
	dir := t.TempDir()
	content := "package main // remote editor probe\n"
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	url, stop := startTestRemote(t, config{}, dir)
	defer stop()
	rc, _, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	cfg := config{piBin: "pi2", streamingBehavior: "steer", configPath: filepath.Join(t.TempDir(), "client.json")}
	a := newApp(cfg)
	a.remote = rc
	a.backend = rc
	a.autoStart = false
	a.languageServers.disabled = true
	a.modelsConfigPath = ""
	a.configuredModels = nil
	a.newTerminal = func(string) (*terminal.Terminal, error) { return nil, errNoTerminalTest }
	a.defaultPath = dir
	a.Layout.DefaultWorkspace = dir
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Layout: "horizontal", Children: []layoutNode{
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

func TestRemoteLSPWithGopls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping gopls in short mode")
	}
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/remotecheck\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := "package main\n\nfunc hello() string { return \"hi\" }\n\nfunc main() {\n\thello()\n}\n"
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")

	url, stop := startTestRemote(t, config{}, dir)
	defer stop()
	rc, _, err := dialRemote(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	prep, err := rc.PrepareLSP(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !prep.OK || prep.Session == "" || prep.Language != "go" {
		t.Fatalf("PrepareLSP = %#v, %v", prep, err)
	}
	if err := rc.LSPOpen(prep.Session, path, "go", text, 1); err != nil {
		t.Fatal(err)
	}
	offset := strings.LastIndex(text, "hello")
	var hover lspHoverResult
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		hover, err = rc.LSPHover(prep.Session, path, offset)
		if err == nil && strings.Contains(hover.Text, "hello") {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil || !strings.Contains(hover.Text, "hello") {
		t.Fatalf("LSPHover = %#v, %v", hover, err)
	}
	if err := rc.LSPCloseDocument(prep.Session, path); err != nil {
		t.Fatal(err)
	}
}

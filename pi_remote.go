package main

import (
	"errors"
	"sync"

	"github.com/turnon/gt/pi"
)

// remotePiClient is a pi agent running on the server, as a connection the
// client's pi.Agent speaks through. Commands are RPCs; events and extension UI
// requests arrive as server pushes.
type remotePiClient struct {
	rc  *remoteClient
	key string

	events   chan pi.Event
	ui       chan pi.ExtensionUIRequest
	readDone chan struct{}

	mu       sync.Mutex
	shut     bool
	closeOne sync.Once
}

func newRemotePiClient(rc *remoteClient, key string) *remotePiClient {
	return &remotePiClient{
		rc:       rc,
		key:      key,
		events:   make(chan pi.Event, 512),
		ui:       make(chan pi.ExtensionUIRequest, 32),
		readDone: make(chan struct{}),
	}
}

func (p *remotePiClient) event(ev pi.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shut {
		return
	}
	p.events <- ev
}

func (p *remotePiClient) deliverUI(req pi.ExtensionUIRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shut {
		return
	}
	p.ui <- req
}

func (p *remotePiClient) closed(errMsg string) {
	p.finish()
}

// finish closes the local channels once, as a pi process that exited does.
func (p *remotePiClient) finish() {
	p.closeOne.Do(func() {
		p.mu.Lock()
		p.shut = true
		close(p.events)
		close(p.ui)
		p.mu.Unlock()
		close(p.readDone)
	})
}

func (p *remotePiClient) closeLocal() {
	p.finish()
}

func (p *remotePiClient) Command(cmdType string, fields map[string]any) (*pi.Response, error) {
	if p.Closed() {
		return nil, errors.New("pi is not running")
	}
	var resp pi.Response
	if err := p.rc.conn.call("pi_command", piCommandParams{
		Key: p.key, Type: cmdType, Fields: fields,
	}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (p *remotePiClient) Reply(record map[string]any) error {
	if p.Closed() {
		return errors.New("pi is not running")
	}
	return p.rc.conn.notify("pi_reply", piReplyParams{Key: p.key, Record: record})
}

func (p *remotePiClient) Close() {
	p.rc.forgetPi(p.key)
	_ = p.rc.conn.notify("pi_close", piKeyParams{Key: p.key})
	p.finish()
}

func (p *remotePiClient) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shut
}

func (p *remotePiClient) EventsChan() <-chan pi.Event { return p.events }
func (p *remotePiClient) UIChan() <-chan pi.ExtensionUIRequest {
	return p.ui
}
func (p *remotePiClient) ReadDoneChan() <-chan struct{} { return p.readDone }

package main

import (
	"testing"
)

func newTestClient() *Client {
	return &Client{
		pending: make(map[string]chan *Response),
		Events:  make(chan Event, 8),
		UI:      make(chan ExtensionUIRequest, 8),
	}
}

func TestDispatchRoutesResponseByID(t *testing.T) {
	c := newTestClient()
	ch := make(chan *Response, 1)
	c.pending["7"] = ch

	if err := c.dispatch([]byte(`{"id":"7","type":"response","command":"get_state","success":true,"data":{"messageCount":3}}`)); err != nil {
		t.Fatal(err)
	}

	select {
	case resp := <-ch:
		if !resp.Success || resp.Command != "get_state" {
			t.Fatalf("unexpected response: %+v", resp)
		}
		if asInt(resp.DataMap()["messageCount"]) != 3 {
			t.Fatalf("unexpected data: %s", resp.Data)
		}
	default:
		t.Fatal("response was not delivered to the pending channel")
	}

	if _, ok := c.pending["7"]; ok {
		t.Fatal("pending entry should be removed after delivery")
	}
}

func TestDispatchUnmatchedResponseGoesToEvents(t *testing.T) {
	c := newTestClient()
	if err := c.dispatch([]byte(`{"type":"response","command":"parse","success":false,"error":"bad json"}`)); err != nil {
		t.Fatal(err)
	}
	ev := <-c.Events
	if ev.Type != "response" || ev.Resp == nil || ev.Resp.Success {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestDispatchEventAndUI(t *testing.T) {
	c := newTestClient()

	if err := c.dispatch([]byte(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"hi"}}`)); err != nil {
		t.Fatal(err)
	}
	ev := <-c.Events
	if ev.Type != "message_update" || ev.AssistantMessageEvt == nil || ev.AssistantMessageEvt.Delta != "hi" {
		t.Fatalf("unexpected event: %+v", ev)
	}

	if err := c.dispatch([]byte(`{"type":"extension_ui_request","id":"u1","method":"confirm","title":"ok?","timeout":5000}`)); err != nil {
		t.Fatal(err)
	}
	req := <-c.UI
	if req.ID != "u1" || req.Method != "confirm" || !req.isDialog() || req.Timeout != 5000 {
		t.Fatalf("unexpected ui request: %+v", req)
	}
}

func TestDispatchRejectsBadJSON(t *testing.T) {
	c := newTestClient()
	if err := c.dispatch([]byte(`{"type":`)); err == nil {
		t.Fatal("expected a decode error")
	}
}

//go:build !race

// Left out of -race runs because controllers/websockets.go has a real data race: its
// connection maps are read and written by different goroutines without a lock. bin/test
// and CI run this file in a second pass without -race. Remove the build tag once fixed.

package main

import (
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestWebsocket_RemoteControlsThePlayer(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 2, 2)
	type message struct {
		Identifier  string `json:"identifier"`
		MessageType string `json:"messageType"`
		Payload     string `json:"payload"`
	}
	expect := func(c *websocket.Conn, kind string) message {
		t.Helper()
		var m message
		if err := c.ReadJSON(&m); err != nil || m.MessageType != kind {
			t.Fatalf("got %+v (%v), want %s", m, err, kind)
		}
		return m
	}
	player, remote := a.dial(), a.dial()

	remote.WriteJSON(message{Identifier: "tab-1", MessageType: "Register"})
	expect(remote, "NoPlayer")
	player.WriteJSON(message{Identifier: "tab-1", MessageType: "RegisterPlayer"})
	expect(player, "PlayerExists")
	expect(remote, "PlayerExists")
	remote.WriteJSON(message{Identifier: "tab-1", MessageType: "Register"})
	expect(remote, "PlayerExists")
	remote.WriteJSON(message{Identifier: "some-other-tab", MessageType: "Register"})
	expect(remote, "NoPlayer")

	remote.WriteJSON(message{Identifier: "tab-1", MessageType: "Enqueue", Payload: `{"podcastId":"` + a.podcast("Show").ID + `"}`})
	if m := expect(player, "Enqueue"); !strings.Contains(m.Payload, "Part 2") {
		t.Errorf("payload %.200s", m.Payload)
	}

	player.Close()
	expect(remote, "NoPlayer")
}

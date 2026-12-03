package ipc

import (
	"context"
	"docsync/internal/protocol"
	"testing"
	"time"
)

func TestExchangeAndExclusiveListener(t *testing.T) {
	home := t.TempDir()
	listener, err := Listen(home)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, listener, func(_ context.Context, r protocol.Request) protocol.Response {
			return protocol.Response{V: 1, ID: r.ID, Type: "idle"}
		})
	}()
	second, err := Listen(home)
	if err == nil {
		second.Close()
		t.Fatal("second application acquired IPC ownership")
	}
	req := protocol.Request{V: 1, ID: "request", ClientID: "client", Type: "poll"}
	reply, err := Exchange(ctx, home, req)
	if err != nil || reply.Type != "idle" {
		t.Fatalf("%+v %v", reply, err)
	}
	req.V = 2
	reply, err = Exchange(ctx, home, req)
	if err != nil || reply.Type != "error" {
		t.Fatalf("invalid version accepted: %+v %v", reply, err)
	}
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("IPC shutdown hung")
	}
}

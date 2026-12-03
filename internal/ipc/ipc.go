// Package ipc isolates the local transport from browser framing and business state.
package ipc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"docsync/internal/protocol"
)

func homeKey(home string) (string, error) {
	identity, err := homeIdentity(home)
	if err != nil {
		return "", err
	}
	user, err := userKey()
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(user + "\n" + identity))
	return hex.EncodeToString(digest[:16]), nil
}

// Serve bounds both concurrent clients and each frame's duration. Closing the
// context closes all accepted connections before returning.
func Serve(ctx context.Context, listener net.Listener, handle func(context.Context, protocol.Request) protocol.Response) error {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 16)
	go func() { <-ctx.Done(); _ = listener.Close() }()
	defer wg.Wait()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			defer conn.Close()
			done := make(chan struct{})
			defer close(done)
			go func() {
				select {
				case <-ctx.Done():
					conn.Close()
				case <-done:
				}
			}()
			_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
			body, err := protocol.ReadFrame(conn, protocol.MaxRequest)
			if err != nil {
				return
			}
			req, err := protocol.DecodeRequest(body)
			var reply protocol.Response
			if err != nil {
				reply = protocol.Error(req.ID, err.Error())
			} else {
				reply = handle(ctx, req)
			}
			_ = protocol.WriteFrame(conn, reply, protocol.MaxResponse)
		}()
	}
}

// Exchange opens a fresh local connection so an already-running native host
// recovers naturally after daemon restart.
func Exchange(ctx context.Context, home string, req protocol.Request) (protocol.Response, error) {
	conn, err := Dial(ctx, home)
	if err != nil {
		return protocol.Response{}, err
	}
	defer conn.Close()
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if err = protocol.WriteFrame(conn, req, protocol.MaxRequest); err != nil {
		return protocol.Response{}, err
	}
	body, err := protocol.ReadFrame(conn, protocol.MaxResponse)
	if err != nil {
		return protocol.Response{}, err
	}
	var reply protocol.Response
	if err = json.Unmarshal(body, &reply); err != nil {
		return reply, err
	}
	if reply.V != protocol.Version || reply.ID != req.ID {
		return reply, errors.New("invalid application response")
	}
	return reply, nil
}

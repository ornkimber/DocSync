// docsync-host is intentionally a small stdio-to-local-IPC bridge.
package main

import (
	"context"
	"docsync/internal/ipc"
	"docsync/internal/protocol"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type settings struct {
	Home          string `json:"home"`
	AllowedOrigin string `json:"allowed_origin"`
}

var originPattern = regexp.MustCompile(`^chrome-extension://[a-p]{32}/$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "DocSync native host:", err)
		os.Exit(1)
	}
}
func run() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(executable), "docsync-host.json"))
	if err != nil {
		return errors.New("native host settings missing; run prepare-native.ps1")
	}
	var cfg settings
	if len(body) > 16384 || json.Unmarshal(body, &cfg) != nil || !filepath.IsAbs(cfg.Home) || !originPattern.MatchString(cfg.AllowedOrigin) {
		return errors.New("invalid native host settings")
	}
	if len(os.Args) < 2 || os.Args[1] != cfg.AllowedOrigin {
		return errors.New("unauthorized extension origin")
	}
	for {
		body, err := protocol.ReadFrame(os.Stdin, protocol.MaxRequest)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("invalid native frame")
		}
		req, err := protocol.DecodeRequest(body)
		var reply protocol.Response
		if err != nil {
			reply = protocol.Error(req.ID, err.Error())
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			reply, err = ipc.Exchange(ctx, cfg.Home, req)
			cancel()
			if err != nil {
				reply = protocol.Error(req.ID, "application_unavailable")
			}
		}
		if err = protocol.WriteFrame(os.Stdout, reply, protocol.MaxResponse); err != nil {
			return errors.New("native output disconnected")
		}
	}
}

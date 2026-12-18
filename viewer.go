package main

import (
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	rex "github.com/LoneWolf38/go-rex"
)

type paneRole string

const (
	incomingPane paneRole = "incoming"
	currentPane  paneRole = "current"
	resultPane   paneRole = "result"
)

func (role paneRole) label() string {
	switch role {
	case incomingPane:
		return "Incoming"
	case currentPane:
		return "Current"
	case resultPane:
		return "Result"
	}
	return ""
}

type viewerState struct {
	Status string
	Merge  *mergeView
}

type paneAction struct {
	Key      string
	Step     int
	Stroke   string
	Text     string
	Revision uint64
}

type viewerPeer struct {
	role    paneRole
	updates chan viewerState
}

type viewerEvent struct {
	peer   *viewerPeer
	action paneAction
	closed bool
}

// withViewerLayer opens the merge editor's panes in a floating Rex layer. Each pane is
// a rexdiff process that connects back to this one over a private Unix socket.
func withViewerLayer(ctx context.Context, dir, sessionQuery string, roles []paneRole, use func(net.Listener, *rex.Conn, string, []*string) error) error {
	// Use a short base path on macOS, where the Unix socket address is limited.
	socketDir, err := os.MkdirTemp("/tmp", "rexdiff-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(socketDir)
	socket := filepath.Join(socketDir, "pane.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return withRexLayer(ctx, sessionQuery, viewerLayout(executable, dir, socket, roles), len(roles),
		func(client *rex.Conn, session string, blocks []*string) error {
			return use(listener, client, session, blocks)
		})
}

// withRexLayer opens layout in a floating layer over the caller's tab (or the session
// that --session names), runs use, and closes the layer again.
func withRexLayer(ctx context.Context, sessionQuery string, layout rexLayout, blockCount int, use func(*rex.Conn, string, []*string) error) (runErr error) {
	query, kind := sessionQuery, rex.TargetKindSession
	if query == "" {
		query, kind = os.Getenv("REX_BLOCK"), rex.TargetKindBlock
	}
	if query == "" {
		return errors.New("run from a Rex terminal or pass --session")
	}
	client, err := connectRex(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	target, err := resolveRexTarget(ctx, client, kind, query)
	if err != nil {
		return err
	}
	if target.SessionID == nil {
		return errors.New("Rex did not return the selected session ID")
	}
	if kind == rex.TargetKindBlock && target.WindowID == nil {
		return errors.New("Rex did not return the invoking pane's window ID")
	}
	session := *target.SessionID
	if err := attachRex(ctx, client, session); err != nil {
		return err
	}
	args, err := viewerLayerArgs(session, target.WindowID, layout)
	if err != nil {
		return err
	}
	layer, err := createViewerLayer(ctx, client, args)
	if err != nil {
		return fmt.Errorf("open Rex layer: %w", err)
	}
	if layer.LayerID == nil || *layer.LayerID == "" {
		return errors.New("Rex did not return the layer ID")
	}
	defer func() {
		if err := closeViewerLayer(client, session, *layer.LayerID); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close Rex layer: %w", err))
		}
	}()
	if len(layer.BlockIds) != blockCount || slices.Contains(layer.BlockIds, nil) {
		return errors.New("Rex did not return all pane IDs")
	}
	return use(client, session, layer.BlockIds)
}

func lineCount(count int) string {
	if count == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", count)
}

func adjacentPane(roles []paneRole, role paneRole, step int) paneRole {
	return roles[(slices.Index(roles, role)+len(roles)+step)%len(roles)]
}

func coordinatePanes(ctx context.Context, listener net.Listener, client *rex.Conn, session string, blocks []*string, roles []paneRole, initialFocus paneRole, snapshot func(paneRole) viewerState, handle func(paneRole, paneAction) (bool, paneRole)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := make(chan viewerEvent)
	acceptErrors := make(chan error, 1)
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				acceptErrors <- err
				return
			}
			go serveViewerPeer(ctx, connection, events)
		}
	}()
	startup := time.NewTimer(12 * time.Second)
	defer startup.Stop()

	peers := make(map[paneRole]*viewerPeer)
	var focusStatus string
	focus := func(role paneRole) {
		if index := slices.Index(roles, role); index >= 0 {
			request, stop := context.WithTimeout(ctx, rexTimeout)
			defer stop()
			_, err := client.SessionFocusBlock(request, rex.SessionFocusBlockArgs{SessionID: session, BlockID: blocks[index]})
			if err != nil {
				focusStatus = "Could not move focus"
			}
		}
	}
	broadcast := func() {
		for _, peer := range peers {
			state := snapshot(peer.role)
			if focusStatus != "" && state.Status == "" {
				state.Status = focusStatus
			}
			select {
			case <-peer.updates:
			default:
			}
			peer.updates <- state
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-startup.C:
			return errors.New("timed out waiting for the Rex panes")
		case err := <-acceptErrors:
			return err
		case event := <-events:
			role := event.peer.role
			if !slices.Contains(roles, role) {
				return fmt.Errorf("unexpected Rex pane for %s", role.label())
			}
			if event.closed {
				if peers[role] == event.peer {
					return nil
				}
				continue
			}
			if event.action.Key == "" {
				if peers[role] != nil {
					return fmt.Errorf("duplicate Rex pane for %s", role.label())
				}
				peers[role] = event.peer
				if len(peers) == len(roles) {
					startup.Stop()
					focus(initialFocus)
				}
				broadcast()
				continue
			}
			focusStatus = ""
			quit, next := handle(role, event.action)
			if quit {
				return nil
			}
			focus(next)
			broadcast()
		}
	}
}

func serveViewerPeer(ctx context.Context, connection net.Conn, events chan<- viewerEvent) {
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { connection.Close() })
	defer stop()
	decoder := gob.NewDecoder(connection)
	connection.SetReadDeadline(time.Now().Add(rexTimeout))
	var role paneRole
	if err := decoder.Decode(&role); err != nil || role.label() == "" {
		return
	}
	connection.SetReadDeadline(time.Time{})
	peer := &viewerPeer{role: role, updates: make(chan viewerState, 1)}
	send := func(event viewerEvent) bool {
		select {
		case events <- event:
			return true
		case <-ctx.Done():
			return false
		}
	}
	if !send(viewerEvent{peer: peer}) {
		return
	}
	peerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go writeViewerState(peerCtx, connection, peer.updates)
	defer send(viewerEvent{peer: peer, closed: true})
	for {
		var action paneAction
		if err := decoder.Decode(&action); err != nil {
			return
		}
		if action.Key != "" && !send(viewerEvent{peer: peer, action: action}) {
			return
		}
	}
}

func writeViewerState(ctx context.Context, connection net.Conn, updates <-chan viewerState) {
	encoder := gob.NewEncoder(connection)
	for {
		select {
		case <-ctx.Done():
			return
		case state := <-updates:
			if err := encoder.Encode(state); err != nil {
				connection.Close()
				return
			}
		}
	}
}

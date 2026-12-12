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
	filesPane    paneRole = "files"
	beforePane   paneRole = "before"
	afterPane    paneRole = "after"
	incomingPane paneRole = "incoming"
	currentPane  paneRole = "current"
	resultPane   paneRole = "result"
)

func (role paneRole) label() string {
	switch role {
	case filesPane:
		return "Files"
	case beforePane:
		return "Before"
	case afterPane:
		return "After"
	case incomingPane:
		return "Incoming"
	case currentPane:
		return "Current"
	case resultPane:
		return "Result"
	}
	return ""
}

type fileEntry struct {
	Status string
	Path   string
}

type viewerState struct {
	Selected int
	Top      int
	Files    []fileEntry
	File     *diffFile
	Status   string
	Merge    *mergeView
	Hunk     int
	Hunks    int
	PrevHunk bool
	NextHunk bool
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

type diffPosition struct {
	selected   int
	top        int
	rowCount   int
	hunkStarts []int
}

func (position *diffPosition) selectFile(files []diffFile, index int) {
	position.selected = min(max(0, index), len(files)-1)
	position.top = 0
	file := files[position.selected]
	position.rowCount = len(file.Summary)
	position.hunkStarts = position.hunkStarts[:0]
	for _, hunk := range file.Hunks {
		position.hunkStarts = append(position.hunkStarts, position.rowCount)
		position.rowCount += len(hunk.Rows)
		if hunk.Header != "" {
			position.rowCount++
		}
	}
	if file.TrailingContext > 0 {
		position.rowCount++
	}
	position.rowCount = max(1, position.rowCount)
}

func (position *diffPosition) scroll(delta int) {
	position.top = min(position.rowCount-1, max(0, position.top+delta))
}

func (position *diffPosition) jump(direction int) {
	if direction > 0 {
		for _, start := range position.hunkStarts {
			if start > position.top {
				position.top = start
				return
			}
		}
		return
	}
	for i := len(position.hunkStarts) - 1; i >= 0; i-- {
		if position.hunkStarts[i] < position.top {
			position.top = position.hunkStarts[i]
			return
		}
	}
}

func openViewer(ctx context.Context, dir, sessionQuery string, files []diffFile, roles []paneRole) error {
	return withViewerLayer(ctx, dir, sessionQuery, roles, func(listener net.Listener, client *rex.Conn, session string, blocks []*string) error {
		return coordinateViewer(ctx, listener, client, session, blocks, files, roles)
	})
}

func withViewerLayer(ctx context.Context, dir, sessionQuery string, roles []paneRole, use func(net.Listener, *rex.Conn, string, []*string) error) (runErr error) {
	query, kind := sessionQuery, rex.TargetKindSession
	if query == "" {
		query, kind = os.Getenv("REX_BLOCK"), rex.TargetKindBlock
	}
	if query == "" {
		return errors.New("run from a Rex terminal or pass --session")
	}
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
	args, err := viewerLayerArgs(session, target.WindowID, executable, dir, socket, roles)
	if err != nil {
		return err
	}
	layer, err := createViewerLayer(ctx, client, args)
	if err != nil {
		return fmt.Errorf("open Rex diff layer: %w", err)
	}
	if layer.LayerID == nil || *layer.LayerID == "" {
		return errors.New("Rex did not return the diff layer ID")
	}
	defer func() {
		if err := closeViewerLayer(client, session, *layer.LayerID); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close Rex diff layer: %w", err))
		}
	}()
	if len(layer.BlockIds) != len(roles) || slices.Contains(layer.BlockIds, nil) {
		return errors.New("Rex did not return all diff pane IDs")
	}
	return use(listener, client, session, layer.BlockIds)
}

func coordinateViewer(ctx context.Context, listener net.Listener, client *rex.Conn, session string, blocks []*string, files []diffFile, roles []paneRole) error {
	entries := make([]fileEntry, len(files))
	for i, file := range files {
		entries[i] = fileEntry{Status: file.Status, Path: file.path()}
	}
	var position diffPosition
	position.selectFile(files, 0)
	state := func(role paneRole) viewerState {
		state := viewerState{Selected: position.selected, Top: position.top}
		if role == filesPane {
			state.Files = entries
		} else {
			state.File = &files[position.selected]
			state.Hunks = len(position.hunkStarts)
			if state.Hunks > 0 {
				index, exact := slices.BinarySearch(position.hunkStarts, position.top)
				state.Hunk = max(1, index)
				if exact {
					state.Hunk = index + 1
				}
				state.PrevHunk = position.top > position.hunkStarts[0]
				state.NextHunk = position.top < position.hunkStarts[state.Hunks-1]
			}
		}
		return state
	}
	handle := func(role paneRole, action paneAction) (bool, paneRole) {
		switch action.Key {
		case "quit":
			return true, ""
		case "focus":
			return false, adjacentPane(roles, role, 1)
		case "focus-back":
			return false, adjacentPane(roles, role, -1)
		case "move":
			if role == filesPane {
				index := min(max(0, position.selected+action.Step), len(files)-1)
				if index != position.selected {
					position.selectFile(files, index)
				}
			} else {
				position.scroll(action.Step)
			}
		case "hunk":
			position.jump(action.Step)
		case "select-file":
			if role == filesPane && action.Step >= 0 && action.Step < len(files) && action.Step != position.selected {
				position.selectFile(files, action.Step)
			}
		}
		return false, ""
	}
	return coordinatePanes(ctx, listener, client, session, blocks, roles, "", state, handle)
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
	previous := -1
	for {
		select {
		case <-ctx.Done():
			return
		case state := <-updates:
			if previous != -1 {
				state.Files = nil
			}
			if state.Selected == previous {
				state.File = nil
			}
			if err := encoder.Encode(state); err != nil {
				connection.Close()
				return
			}
			previous = state.Selected
		}
	}
}

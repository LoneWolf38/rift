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
	Cursor   int
	Revision uint64
	PutLeft  bool
	PutRight bool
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
	cursor     int
	height     int
	rowCount   int
	hunkStarts []int
	file       diffFile
}

func (position *diffPosition) selectFile(files []diffFile, index int) {
	position.selected = min(max(0, index), len(files)-1)
	position.top, position.cursor = 0, 0
	file := files[position.selected]
	position.file = file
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
	position.cursor = position.firstChange(0)
	position.follow()
}

// scroll moves the view and keeps the cursor on screen.
func (position *diffPosition) scroll(delta int) {
	position.top = min(position.rowCount-1, max(0, position.top+delta))
	if position.height > 0 {
		position.cursor = min(max(position.cursor, position.top), position.top+position.height-1, position.rowCount-1)
	}
}

// moveCursor moves the cursor and scrolls just enough to keep it on screen.
func (position *diffPosition) moveCursor(delta int) {
	position.cursor = min(position.rowCount-1, max(0, position.cursor+delta))
	position.follow()
}

func (position *diffPosition) follow() {
	if position.cursor < position.top {
		position.top = position.cursor
	}
	if position.height > 0 && position.cursor >= position.top+position.height {
		position.top = position.cursor - position.height + 1
	}
}

func (position *diffPosition) jump(direction int) {
	target := -1
	if direction > 0 {
		for _, start := range position.hunkStarts {
			if start > position.top {
				target = start
				break
			}
		}
	} else {
		for i := len(position.hunkStarts) - 1; i >= 0; i-- {
			if position.hunkStarts[i] < position.top {
				target = position.hunkStarts[i]
				break
			}
		}
	}
	if target < 0 {
		return
	}
	position.top = target
	position.cursor = position.firstChange(target)
	position.follow()
}

// firstChange returns the first changed row at or after row, or row when there is none.
// Every hunk holds a change, so from a hunk's first row this finds that hunk's first change.
func (position *diffPosition) firstChange(row int) int {
	for candidate := row; candidate < position.rowCount; candidate++ {
		if hunk, index, ok := position.rowAt(candidate); ok {
			line := position.file.Hunks[hunk].Rows[index]
			if line.Before.Changed || line.After.Changed {
				return candidate
			}
		}
	}
	return row
}

// rowAt maps a displayed row to its hunk and row within the hunk.
func (position *diffPosition) rowAt(row int) (hunk, index int, ok bool) {
	for i, start := range position.hunkStarts {
		first := start
		if position.file.Hunks[i].Header != "" {
			first++
		}
		if row >= first && row < first+len(position.file.Hunks[i].Rows) {
			return i, row - first, true
		}
	}
	return 0, 0, false
}

// changeBlock returns the run of changed rows around the cursor.
func (position *diffPosition) changeBlock() (hunk, start, end int, ok bool) {
	hunk, index, ok := position.rowAt(position.cursor)
	if !ok {
		return 0, 0, 0, false
	}
	rows := position.file.Hunks[hunk].Rows
	changed := func(i int) bool { return rows[i].Before.Changed || rows[i].After.Changed }
	if !changed(index) {
		return 0, 0, 0, false
	}
	start, end = index, index+1
	for start > 0 && changed(start-1) {
		start--
	}
	for end < len(rows) && changed(end) {
		end++
	}
	return hunk, start, end, true
}

func openViewer(ctx context.Context, dir string, options diffOptions, files []diffFile, roles []paneRole) error {
	editor, err := newDiffEditor(ctx, dir, options)
	if err != nil {
		return err
	}
	return withViewerLayer(ctx, dir, options.session, roles, func(listener net.Listener, client *rex.Conn, session string, blocks []*string) error {
		return coordinateViewer(ctx, listener, client, session, blocks, files, roles, editor)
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

func coordinateViewer(ctx context.Context, listener net.Listener, client *rex.Conn, session string, blocks []*string, files []diffFile, roles []paneRole, editor *diffEditor) error {
	entries := make([]fileEntry, len(files))
	for i, file := range files {
		entries[i] = fileEntry{Status: file.Status, Path: file.path()}
	}
	var position diffPosition
	position.selectFile(files, 0)
	var revision uint64
	var status string
	state := func(role paneRole) viewerState {
		state := viewerState{Selected: position.selected, Top: position.top, Status: status, Revision: revision}
		if role == filesPane {
			state.Files = entries
		} else {
			state.File = &files[position.selected]
			state.Cursor = position.cursor
			state.PutLeft, state.PutRight = editor.canPut(files[position.selected], position.selected)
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
	// refresh reloads a file's diff after a write and keeps the view near where it was.
	refresh := func(index int) {
		fresh, err := editor.reload(ctx, files[index], index)
		if err != nil {
			status = err.Error()
			return
		}
		files[index] = fresh
		revision++
		if index != position.selected {
			position.selectFile(files, index)
			return
		}
		top, cursor := position.top, position.cursor
		position.selectFile(files, index)
		position.top = min(top, position.rowCount-1)
		position.cursor = min(cursor, position.rowCount-1)
		position.follow()
	}
	handle := func(role paneRole, action paneAction) (bool, paneRole) {
		status = ""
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
				position.moveCursor(action.Step)
			}
		case "cursor":
			position.moveCursor(action.Step)
		case "cursor-to":
			position.moveCursor(action.Step - position.cursor)
		case "scroll":
			position.scroll(action.Step)
		case "resize":
			position.height = max(0, action.Step)
			position.follow()
		case "put":
			hunk, start, end, ok := position.changeBlock()
			if !ok {
				status = "Move the cursor onto a change to copy it"
				break
			}
			toAfter := action.Step > 0
			copied, err := editor.put(ctx, files[position.selected], position.selected, hunk, start, end, toAfter)
			if err != nil {
				status = err.Error()
				break
			}
			refresh(position.selected)
			if status == "" {
				status = fmt.Sprintf("Copied %s to %s (u undoes)", lineCount(copied), map[bool]string{true: "After", false: "Before"}[toAfter])
			}
		case "undo":
			index, err := editor.revert()
			if err != nil {
				status = err.Error()
				break
			}
			refresh(index)
			if status == "" {
				status = "Undid the last copy"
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
	previous, previousRevision := -1, uint64(0)
	for {
		select {
		case <-ctx.Done():
			return
		case state := <-updates:
			if previous != -1 {
				state.Files = nil
			}
			if state.Selected == previous && state.Revision == previousRevision {
				state.File = nil
			}
			if err := encoder.Encode(state); err != nil {
				connection.Close()
				return
			}
			previous, previousRevision = state.Selected, state.Revision
		}
	}
}

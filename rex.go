package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	rex "github.com/LoneWolf38/go-rex"
)

const rexTimeout = 5 * time.Second

func connectRex(ctx context.Context) (*rex.Conn, error) {
	if os.Getenv("REX_SERVER") == "" {
		return nil, errors.New("REX_SERVER is unset (run from a Rex terminal)")
	}
	setup, cancel := context.WithTimeout(ctx, rexTimeout)
	defer cancel()
	client, err := rex.New(setup,
		rex.WithClientInfo(rex.ClientInfo{Kind: rex.ClientKindCLI, Name: "rexdiff"}),
		rex.WithTimeout(rexTimeout),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to Rex: %w", err)
	}
	return client, nil
}

func resolveRexTarget(ctx context.Context, client *rex.Conn, kind, query string) (rex.TargetCompleteResultCompletionItemTarget, error) {
	if query == "" {
		return rex.TargetCompleteResultCompletionItemTarget{}, errors.New("run from a Rex terminal or pass --session")
	}
	reply, err := client.TargetResolve(ctx, rex.TargetResolveArgs{
		Kinds: []string{kind}, Queries: []string{query},
	})
	if err != nil {
		return rex.TargetCompleteResultCompletionItemTarget{}, err
	}
	if len(reply.Result.Results) != 1 {
		return rex.TargetCompleteResultCompletionItemTarget{}, fmt.Errorf("Rex returned no result for %q", query)
	}
	result := reply.Result.Results[0]
	if result.Status != "resolved" || result.Target == nil {
		return rex.TargetCompleteResultCompletionItemTarget{}, fmt.Errorf("Rex %s %q: %s", kind, query, result.Status)
	}
	return *result.Target, nil
}

func attachRex(ctx context.Context, client *rex.Conn, session string) error {
	_, err := client.SessionAttach(ctx, rex.SessionAttachArgs{SessionID: session})
	return err
}

type rexLayout struct {
	Block *rexTerminal `json:"block,omitempty"`
	Split *rexSplit    `json:"split,omitempty"`
}

type rexTerminal struct {
	Flavor  string             `json:"flavor"`
	Label   string             `json:"label"`
	Options rexTerminalOptions `json:"options"`
}

type rexTerminalOptions struct {
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
	Shell   string   `json:"shell"`
	Login   bool     `json:"login"`
}

type rexSplit struct {
	Direction string    `json:"direction"`
	Ratio     float64   `json:"ratio"`
	Before    rexLayout `json:"before"`
	After     rexLayout `json:"after"`
}

func terminalLayout(label, cwd string, argv []string) rexLayout {
	return rexLayout{Block: &rexTerminal{
		Flavor: rex.TerminalShellFlavor, Label: label,
		Options: rexTerminalOptions{Command: argv, Cwd: cwd, Shell: "none"},
	}}
}

func (layout rexLayout) object() (rex.Object, error) {
	data, err := json.Marshal(layout)
	if err != nil {
		return nil, err
	}
	var object rex.Object
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	return object, nil
}

func viewerLayout(executable, cwd, socket string, roles []paneRole) rexLayout {
	pane := func(role paneRole) rexLayout {
		return terminalLayout(role.label(), cwd, []string{executable, "_pane", socket, string(role)})
	}
	if roles[0] == incomingPane {
		return rexLayout{Split: &rexSplit{
			Direction: rex.SplitDirectionVertical, Ratio: 0.47,
			Before: rexLayout{Split: &rexSplit{
				Direction: rex.SplitDirectionHorizontal, Ratio: 0.5,
				Before: pane(incomingPane), After: pane(currentPane),
			}},
			After: pane(resultPane),
		}}
	}
	sides := rexLayout{Split: &rexSplit{
		Direction: rex.SplitDirectionHorizontal, Ratio: 0.5,
		Before: pane(beforePane), After: pane(afterPane),
	}}
	if len(roles) == 2 {
		return sides
	}
	return rexLayout{Split: &rexSplit{
		Direction: rex.SplitDirectionHorizontal, Ratio: 0.24, Before: pane(filesPane), After: sides,
	}}
}

func viewerLayerArgs(session string, window *string, executable, dir, socket string, roles []paneRole) (rex.SessionNewLayerArgs, error) {
	layout, err := viewerLayout(executable, dir, socket, roles).object()
	if err != nil {
		return rex.SessionNewLayerArgs{}, err
	}
	var key [16]byte
	rand.Read(key[:])
	return rex.SessionNewLayerArgs{
		SessionID: session, WindowID: window, Bounds: [4]float64{0.05, 0.05, 0.90, 0.90},
		Layout: layout, Focus: new(true), IdempotencyKey: new(hex.EncodeToString(key[:])),
	}, nil
}

func createViewerLayer(ctx context.Context, client *rex.Conn, args rex.SessionNewLayerArgs) (rex.SessionNewLayerResult, error) {
	for attempt := 0; ; attempt++ {
		request, cancel := context.WithTimeout(ctx, rexTimeout)
		reply, err := client.SessionNewLayer(request, args)
		cancel()
		if attempt != 0 || ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
			return reply.Result, err
		}
	}
}

func closeViewerLayer(client *rex.Conn, session, layer string) error {
	ctx, cancel := context.WithTimeout(context.Background(), rexTimeout)
	defer cancel()
	if !client.Connected() {
		var err error
		client, err = connectRex(ctx)
		if err != nil {
			return err
		}
		defer client.Close()
		if err := attachRex(ctx, client, session); err != nil {
			return err
		}
	}
	_, err := client.SessionCloseLayer(ctx, rex.SessionCloseLayerArgs{
		SessionID: session, LayerID: &layer,
	})
	if isRexNotFound(err) {
		return nil
	}
	return err
}

func isRexNotFound(err error) bool {
	var apiError *rex.APIError
	return errors.As(err, &apiError) && apiError.Code == rex.ErrorCodeNotFound
}

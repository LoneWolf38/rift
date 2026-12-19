package main

import (
	"fmt"
	"slices"
)

// paneRole names one of the merge editor's three panes.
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

func lineCount(count int) string {
	if count == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", count)
}

func adjacentPane(roles []paneRole, role paneRole, step int) paneRole {
	return roles[(slices.Index(roles, role)+len(roles)+step)%len(roles)]
}

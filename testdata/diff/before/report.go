package report

import (
	"fmt"
	"io"
	"strings"
)

type Entry struct {
	Name  string
	Count int
}

type Report struct {
	Title   string
	Entries []Entry
}

func New(title string) *Report {
	return &Report{Title: strings.TrimSpace(title)}
}

func (r *Report) Add(name string, count int) {
	r.Entries = append(r.Entries, Entry{Name: name, Count: count})
}

func (r *Report) Total() int {
	total := 0
	for _, entry := range r.Entries {
		total += entry.Count
	}
	return total
}

func (r *Report) Write(w io.Writer) error {
	if _, err := fmt.Fprintln(w, r.Title); err != nil {
		return err
	}
	for _, entry := range r.Entries {
		if _, err := fmt.Fprintf(w, "%s: %d\n", entry.Name, entry.Count); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "Total: %d\n", r.Total())
	return err
}

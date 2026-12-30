package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

// sessionSearchState is one conversation pane's session history search: the
// keyword field, the match switches, and the matches grouped by session.
type sessionSearchState struct {
	Query     *ui.Signal[string]
	Roles     *ui.Signal[[]string]
	MatchCase *ui.Signal[bool]
	Regex     *ui.Signal[bool]
	Results   *ui.Signal[[]pi.SessionGroup]
	Status    *ui.Signal[string]
	Searching *ui.Signal[bool]
	Collapsed *ui.Set[string]

	gen    int
	cancel context.CancelFunc
}

var defaultSessionSearchRoles = []string{pi.SessionRoleUser}

func newSessionSearchState() *sessionSearchState {
	return &sessionSearchState{
		Query:     ui.NewSignal(""),
		Roles:     ui.NewSignalFunc(append([]string(nil), defaultSessionSearchRoles...), slices.Equal[[]string]),
		MatchCase: ui.NewSignal(false),
		Regex:     ui.NewSignal(false),
		Results:   ui.NewSignalFunc[[]pi.SessionGroup](nil, nil),
		Status:    ui.NewSignal(""),
		Searching: ui.NewSignal(false),
		Collapsed: ui.NewSet[string](),
	}
}

// cancelSearch stops the pane's running session search, if any.
func (st *sessionSearchState) cancelSearch() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
}

// reset clears the pane's search, stopping any search still running.
func (st *sessionSearchState) reset() {
	st.cancelSearch()
	st.gen++
	st.Query.Set("")
	st.Roles.Set(append([]string(nil), defaultSessionSearchRoles...))
	st.MatchCase.Set(false)
	st.Regex.Set(false)
	st.Results.Set(nil)
	st.Status.Set("")
	st.Searching.Set(false)
}

// sessionSearchWatchKey is what the session menu watches to run a search
// again: the query and options, and the saved sessions it searches.
func sessionSearchWatchKey(g *pi.Agent, st *sessionSearchState) string {
	sessions := g.Sessions.Get()
	var b strings.Builder
	fmt.Fprintf(&b, "%s\x00%s\x00%t\x00%t\x00", st.Query.Get(), strings.Join(st.Roles.Get(), ","), st.MatchCase.Get(), st.Regex.Get())
	for _, s := range sessions {
		b.WriteString(s.Path)
		b.WriteByte(0)
	}
	return b.String()
}

// runSessionSearch searches the saved sessions' full histories for the
// menu's query off the main thread, canceling an earlier query's search and
// dropping its results if they arrive anyway.
func (a *app) runSessionSearch(c *conversation, g *pi.Agent, st *sessionSearchState) {
	st.cancelSearch()
	st.gen++
	gen := st.gen
	query := strings.TrimSpace(st.Query.Peek())
	if query == "" {
		st.Searching.Set(false)
		st.Results.Set(nil)
		st.Status.Set("")
		return
	}
	roles := append([]string(nil), st.Roles.Peek()...)
	if len(roles) == 0 {
		st.Searching.Set(false)
		st.Results.Set(nil)
		st.Status.Set("Choose a message type.")
		return
	}
	sessions := g.Sessions.Peek()
	if len(sessions) == 0 {
		sessions = a.ListSessions(c.path)
	}
	opts := pi.SessionSearchOptions{
		MatchCase: st.MatchCase.Peek(),
		Regex:     st.Regex.Peek(),
		Roles:     roles,
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.Results.Set(nil)
	st.Status.Set("")
	if a.remote == nil && sessionFilesSmall(sessions) {
		groups, matches, err := pi.SearchSessionFiles(ctx, sessions, query, opts)
		cancel()
		st.applyResults(gen, groups, matches, err)
		return
	}
	st.Searching.Set(true)
	go func() {
		defer cancel()
		var (
			groups  []pi.SessionGroup
			matches int
			err     error
		)
		if a.remote != nil {
			groups, matches, err = a.remote.SearchSessions(ctx, c.path, query, opts)
		} else {
			groups, matches, err = pi.SearchSessionFiles(ctx, sessions, query, opts)
		}
		a.post(func() {
			st.applyResults(gen, groups, matches, err)
		})
	}()
}

// sessionFilesSmall reports whether the sessions are small enough to search
// in place, without a frame's wait, while larger histories run in the
// background.
func sessionFilesSmall(sessions []pi.SessionInfo) bool {
	const limit = 1 << 20
	var total int64
	for _, s := range sessions {
		if s.Path == "" {
			continue
		}
		info, err := os.Stat(s.Path)
		if err != nil {
			continue
		}
		total += info.Size()
		if total > limit {
			return false
		}
	}
	return true
}

// applyResults publishes a completed session search, if it is still the
// pane's latest.
func (st *sessionSearchState) applyResults(gen int, groups []pi.SessionGroup, matches int, err error) {
	if st.gen != gen {
		return
	}
	st.cancel = nil
	st.Searching.Set(false)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		st.Results.Set(nil)
		st.Status.Set("Invalid regular expression: " + err.Error())
		return
	}
	st.Results.Set(groups)
	if matches == 0 {
		st.Status.Set("No matches.")
		return
	}
	st.Status.Set(fmt.Sprintf("%s in %s",
		pluralCount(matches, "match", "matches"),
		pluralCount(len(groups), "session", "sessions")))
}

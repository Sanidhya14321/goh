package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/localapi"
	"github.com/Sanidhya14321/goh/internal/remote"
	agent "github.com/Sanidhya14321/goh/internal/runtime"
	"github.com/Sanidhya14321/goh/internal/session"
	"github.com/Sanidhya14321/goh/internal/tui"
)

// runAttach implements `goh attach [ADDRESS]`: the terminal UI for a running
// `goh serve`. Prompts run on the server (its model, tools, grants and
// sandbox); approvals and questions are answered here. The UI reads the
// session journal the server writes, so it never takes the writer lock;
// operations that would write the session locally are refused.
func runAttach(args []string) error {
	f := flag.NewFlagSet("attach", flag.ContinueOnError)
	sessionID := f.String("session", "", "server session to open")
	continueLast := f.Bool("continue", false, "open the server project's most recent session")
	ack := f.Bool("acknowledge-uncertain", false, "let the first prompt continue past interrupted effects, after inspecting the project")
	tokenEnv := f.String("token-env", "HARNESS_SERVER_TOKEN", "environment variable holding the server token")
	// Flags may come before or after the address.
	var positional []string
	for {
		if err := f.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if f.NArg() == 0 {
			break
		}
		positional = append(positional, f.Arg(0))
		args = f.Args()[1:]
	}
	address := "http://127.0.0.1:4096"
	switch len(positional) {
	case 0:
	case 1:
		address = positional[0]
	default:
		return errors.New("usage: goh attach [ADDRESS] [--session ID | --continue] [--token-env NAME]")
	}
	if *continueLast && *sessionID != "" {
		return errors.New("use either --continue or --session, not both")
	}
	token := os.Getenv(*tokenEnv)
	// Tools never run here, but keep the token out of any child process.
	_ = os.Unsetenv(*tokenEnv)
	client, err := remote.New(address, token)
	if err != nil {
		return err
	}
	ctx := context.Background()
	info, err := client.Info(ctx)
	if err != nil {
		return err
	}
	id := *sessionID
	if *continueLast {
		// The latest activity, as goh chat --continue picks; a server
		// without the endpoint falls back to the newest created.
		if latest, err := client.Latest(ctx); err == nil {
			if latest != "" {
				id = latest
			}
		} else {
			list, err := client.Sessions(ctx)
			if err != nil {
				return err
			}
			if latest := newestSession(list); latest != "" {
				id = latest
			}
		}
	}
	if id == "" {
		if id, err = client.Create(ctx); err != nil {
			return err
		}
	}
	// The acknowledgment covers the session it was given for, and only its
	// first prompt: switching sessions never carries it to another journal.
	var acknowledged ackGate
	if *ack {
		acknowledged.session = id
	}
	notice, draft := fmt.Sprintf("Attached to %s (project %s).", address, info.Project), ""
	defer tui.StartHost()()
	for {
		a, err := attachedAgent(info, id)
		if err != nil {
			return err
		}
		a.Remote = func(ctx context.Context, prompt string) (string, error) {
			// Handlers are read at call time: the UI installs its own.
			status, err := client.Run(ctx, id, prompt, acknowledged.take(id), remote.Handlers{Emit: a.Emit, Approve: a.Approve, Ask: a.Ask})
			return status, err
		}
		a.RemoteSteer = client.Steer
		// The server wrote the run to its journal; the view reloads it on the
		// interface's own event loop (never from this worker, which would
		// replace the store while the screen reads it).
		sessionForView := id
		a.RemoteRefresh = func() { reloadAttached(a, info, sessionForView) }
		tui.Version = version
		err = tui.Run(a, notice, draft)
		var nav *tui.ChatNavigation
		if !errors.As(err, &nav) {
			return err
		}
		notice, draft = "", nav.Draft
		switch nav.Action {
		case "new":
			// A failed create keeps the current session (and the draft).
			if created, err := client.Create(ctx); err != nil {
				notice = "Could not create a session on the server: " + err.Error()
			} else {
				id = created
			}
		case "sessions":
			list, err := client.Sessions(ctx)
			if err != nil {
				notice = err.Error()
				break
			}
			selected, chosen, err := tui.SelectSessionReadOnly(list, info.SessionDir, id, info.Project)
			if err != nil {
				notice = err.Error()
			} else if chosen && selected != "" {
				id = selected
			} else if chosen {
				// The picker's new-session row.
				if created, err := client.Create(ctx); err != nil {
					notice = "Could not create a session on the server: " + err.Error()
				} else {
					id = created
				}
			}
		default:
			notice = fmt.Sprintf("/%s is not available while attached; the server's configuration and history are managed on the server.", nav.Action)
		}
	}
}

// ackGate holds an --acknowledge-uncertain for one session's first prompt.
type ackGate struct{ session string }

// take reports whether a prompt to id carries the acknowledgment, spending it.
func (g *ackGate) take(id string) bool {
	if g.session == "" || g.session != id {
		return false
	}
	g.session = ""
	return true
}

// attachedAgent builds an agent over a read-only view of the server's
// session, for display; its runs are delegated to the server.
func attachedAgent(info localapi.Info, id string) (*agent.Agent, error) {
	store, err := session.OpenReadOnly(info.SessionDir, id, info.Project)
	if err != nil {
		return nil, fmt.Errorf("cannot read the server's session %s: %w", id, err)
	}
	c := core.Defaults()
	c.SessionDir = info.SessionDir
	c.Model, c.Agent = info.Model, info.Agent
	if c.Model == "" {
		c.Model = "server"
	}
	return agent.New(c, store)
}

// reloadAttached refreshes history and tasks after a run the server wrote.
func reloadAttached(a *agent.Agent, info localapi.Info, id string) {
	fresh, err := attachedAgent(info, id)
	if err != nil {
		return
	}
	a.Store, a.History, a.Todos = fresh.Store, fresh.History, fresh.Todos
}

// newestSession picks the latest session; IDs start with a sortable UTC
// timestamp.
func newestSession(list []session.Info) string {
	newest := ""
	for _, s := range list {
		newest = max(newest, s.ID)
	}
	return newest
}
